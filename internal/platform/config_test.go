package platform

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestConfigKeys(t *testing.T) {
	keys := ConfigKeys()
	want := []string{"server.listen", "postgres.dsn", "clickhouse.dsn"}
	var got []string
	envs := map[string]bool{}
	for _, k := range keys {
		got = append(got, k.Path)
		if envs[k.Env] {
			t.Errorf("two keys share the environment variable %s", k.Env)
		}
		envs[k.Env] = true
		if k.Env == ConfigFileEnv {
			t.Errorf("%s uses %s, which names the configuration file", k.Path, ConfigFileEnv)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("keys = %v, want %v", got, want)
	}
	if keys[0].Env != "GUMPTION_SERVER_LISTEN" || keys[0].Default != ":8080" || keys[0].Secret {
		t.Errorf("server.listen = %+v", keys[0])
	}
	if !keys[1].Secret || !keys[2].Secret {
		t.Error("the DSNs must be secret")
	}
}

func TestConfigKeysRejectsBadStructs(t *testing.T) {
	type noTag struct{ A string }
	type noDoc struct {
		A string `config:"a"`
	}
	type badType struct {
		A []string `config:"a" doc:"x"`
	}
	for name, typ := range map[string]reflect.Type{
		"no config tag":    reflect.TypeFor[noTag](),
		"no doc tag":       reflect.TypeFor[noDoc](),
		"unsupported type": reflect.TypeFor[badType](),
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), name) {
					t.Errorf("panic = %v, want one about %q", r, name)
				}
			}()
			var keys []ConfigKey
			collectKeys(typ, nil, nil, &keys)
		})
	}
}

func TestFormat(t *testing.T) {
	type durations struct {
		D time.Duration `config:"d" doc:"x"`
	}
	if got := formatValue(reflect.ValueOf(90 * time.Second)); got != "1m30s" {
		t.Errorf("formatValue(duration) = %q", got)
	}
	c := DefaultConfig()
	k := ConfigKeys()[0]
	k.Field(&c).SetString(":9999")
	if c.Server.Listen != ":9999" || k.Format(&c) != ":9999" {
		t.Errorf("Field/Format: listen = %q", c.Server.Listen)
	}
	var keys []ConfigKey
	collectKeys(reflect.TypeFor[durations](), nil, nil, &keys)
	if len(keys) != 1 || keys[0].Type != "duration" || keys[0].Env != "GUMPTION_D" {
		t.Errorf("duration key = %+v", keys)
	}
}
