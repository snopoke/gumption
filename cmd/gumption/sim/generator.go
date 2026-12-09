package sim

import (
	"container/heap"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/snopoke/gumption/internal/domain"
)

// Options say when and how fast the simulated runs are enqueued.
type Options struct {
	Start    time.Time     // when the first run may be enqueued
	Duration time.Duration // runs are enqueued in [Start, Start+Duration)
	Rate     float64       // runs enqueued per second, on average (a Poisson process)
	Seed     uint64        // the same seed, profile and options give the same events
}

// MaxRate bounds Options.Rate.
const MaxRate = 1_000_000

// Generator produces the events of the simulated runs in timestamp order.
// It queues one attempt of a run at a time and one heartbeat per attempt,
// so its memory grows with the attempts in flight (about rate × the time an
// attempt spends queued and running), not with retries or heartbeats.
// Runs are enqueued during the window of the Options; the later events of a
// run (its start, retries and end) follow even when they fall after it.
type Generator struct {
	p       Profile
	rng     *rand.Rand
	next    time.Time // enqueue time of the next run
	end     time.Time
	rate    float64
	pending eventQueue
	seq     uint64
	types   []float64 // cumulative task type weights
	tenants []float64 // cumulative tenant weights
	workers []string
	tagKeys []string // sorted keys of p.Tags
}

// New checks the profile and options and returns a generator.
func New(p Profile, o Options) (*Generator, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if o.Duration <= 0 {
		return nil, errors.New("duration must be more than 0")
	}
	if !(o.Rate > 0 && o.Rate <= MaxRate) { // also rejects NaN
		return nil, fmt.Errorf("rate must be more than 0 and at most %d runs per second", MaxRate)
	}
	// Not for security: the simulation must be reproducible from its seed.
	rng := rand.New(rand.NewPCG(o.Seed, o.Seed^0x9e3779b97f4a7c15)) //nolint:gosec // reproducible simulation, not security
	g := &Generator{
		p:       p,
		rng:     rng,
		end:     o.Start.Add(o.Duration),
		rate:    o.Rate,
		tagKeys: p.Tags.sortedKeys(),
	}
	var sum float64
	for _, t := range p.TaskTypes {
		sum += t.Weight
		g.types = append(g.types, sum)
	}
	sum = 0
	for i := range p.Tenants {
		sum += 1 / float64(i+1) // Zipf: the first tenants are the busiest
		g.tenants = append(g.tenants, sum)
	}
	for i := range p.Workers {
		g.workers = append(g.workers, fmt.Sprintf("celery@sim-worker-%02d:%d", i+1, 1000+rng.IntN(30_000)))
	}
	g.next = o.Start.Add(g.interArrival())
	return g, nil
}

// Next returns the next event in timestamp order, and false when every run
// enqueued in the window has finished.
func (g *Generator) Next() (domain.Event, bool) {
	for g.next.Before(g.end) && (g.pending.Len() == 0 || !g.pending[0].ev.TS.Before(g.next)) {
		g.simulateRun(g.next)
		g.next = g.next.Add(g.interArrival())
	}
	if g.pending.Len() == 0 {
		return domain.Event{}, false
	}
	item, ok := heap.Pop(&g.pending).(queued)
	if !ok {
		panic("sim: event queue holds a foreign item")
	}
	if next := item.ev.TS.Add(item.every); item.every > 0 && next.Before(item.until) {
		hb := item.ev
		hb.TS = next
		g.emitHeartbeat(hb, item.every, item.until)
	}
	if r := item.retry; r != nil {
		g.simulateAttempt(r.spec, r.attempt, r.at)
	}
	return item.ev, true
}

// emit queues one event of a run.
func (g *Generator) emit(ev domain.Event) { g.push(queued{ev: ev}) }

// emitHeartbeat queues a heartbeat that is followed by another every
// `every` until `until`.
func (g *Generator) emitHeartbeat(ev domain.Event, every time.Duration, until time.Time) {
	g.push(queued{ev: ev, every: every, until: until})
}

func (g *Generator) push(item queued) {
	item.ev.Version = domain.ProtocolVersion
	item.ev.EventID = g.uuidV7(item.ev.TS)
	g.seq++
	item.seq = g.seq
	heap.Push(&g.pending, item)
}

func (g *Generator) interArrival() time.Duration {
	return time.Duration(g.rng.ExpFloat64() / g.rate * float64(time.Second))
}

// sample draws from the log-normal distribution with d's median and p95.
func (g *Generator) sample(d Distribution) time.Duration {
	const z95 = 1.6448536269514722 // the standard normal's 95th percentile
	mu := math.Log(float64(d.MedianMS))
	sigma := math.Log(float64(d.P95MS)/float64(d.MedianMS)) / z95
	// The explicit conversion stops the compiler from fusing the multiply
	// and add (FMA, e.g. on arm64), so every platform gets the same bits.
	ms := math.Exp(mu + float64(sigma*g.rng.NormFloat64()))
	return millis(min(ms, maxMillis))
}

func (g *Generator) chance(p float64) bool { return g.rng.Float64() < p }

// pick returns the index that a uniform draw lands on in cumulative weights.
func (g *Generator) pick(cum []float64) int {
	x := g.rng.Float64() * cum[len(cum)-1]
	for i, c := range cum {
		if x < c {
			return i
		}
	}
	return len(cum) - 1
}

func (g *Generator) choose(values []string) string { return values[g.rng.IntN(len(values))] }

// uuidV7 returns a UUIDv7 for an event at ts: the Unix millisecond
// timestamp, then version, variant and random bits from the seeded source.
func (g *Generator) uuidV7(ts time.Time) string {
	var b [16]byte
	binary.BigEndian.PutUint64(b[0:8], uint64(ts.UnixMilli())<<16|g.rng.Uint64()&0xffff)
	binary.BigEndian.PutUint64(b[8:16], g.rng.Uint64())
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

// uuidV4 returns a random UUID from the seeded source, used as a task ID.
func (g *Generator) uuidV4() string {
	var b [16]byte
	binary.BigEndian.PutUint64(b[0:8], g.rng.Uint64())
	binary.BigEndian.PutUint64(b[8:16], g.rng.Uint64())
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return formatUUID(b)
}

func formatUUID(b [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func millis(ms float64) time.Duration { return time.Duration(ms * float64(time.Millisecond)) }

// queued is one pending event; seq breaks ties between equal timestamps in
// the order the events were made, so the output is deterministic. A
// heartbeat with every > 0 is followed by another until `until`; a retried
// event with retry set opens the next attempt.
type queued struct {
	ev    domain.Event
	seq   uint64
	every time.Duration
	until time.Time
	retry *nextAttempt
}

// eventQueue is a min-heap of pending events by (timestamp, seq).
type eventQueue []queued

func (q eventQueue) Len() int { return len(q) }

func (q eventQueue) Less(i, j int) bool {
	if c := q[i].ev.TS.Compare(q[j].ev.TS); c != 0 {
		return c < 0
	}
	return q[i].seq < q[j].seq
}

func (q eventQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }

func (q *eventQueue) Push(x any) {
	item, ok := x.(queued)
	if !ok {
		panic("sim: pushed a foreign item onto the event queue")
	}
	*q = append(*q, item)
}

func (q *eventQueue) Pop() any {
	old := *q
	item := old[len(old)-1]
	*q = old[:len(old)-1]
	return item
}
