package sim

// DefaultProfile is the workload `gumption sim` generates without --profile:
// a small web app with a chat queue, a default queue and a slow reports
// queue, five tenants, and a mix of healthy, flaky and slow task types.
// `gumption sim --print-profile` prints it as a starting point for a custom
// profile.
func DefaultProfile() Profile {
	return Profile{
		Env:       "prod",
		Workers:   6,
		Heartbeat: 30_000,
		Tenants:   []string{"acme", "globex", "initech", "umbrella", "hooli"},
		Tags:      TagChoices{"region": {"eu-west-1", "us-east-1"}},
		TaskTypes: []TaskType{
			{
				Name: "apps.chat.tasks.send_message", Queue: "chat", Weight: 40,
				Duration:    Distribution{MedianMS: 180, P95MS: 900},
				Wait:        Distribution{MedianMS: 40, P95MS: 400},
				FailureRate: 0.03, RetryRate: 0.8, MaxRetries: 3,
				SlowRate: 0.01, SlowFactor: 25,
				Errors: []ErrorKind{
					{Type: "httpx.ReadTimeout", Message: "timed out"},
					{Type: "openai.RateLimitError", Message: "Rate limit reached"},
				},
				Tags: TagChoices{"channel": {"web", "whatsapp", "slack"}},
			},
			{
				Name: "apps.chat.tasks.summarize_session", Queue: "chat", Weight: 10,
				Duration:    Distribution{MedianMS: 2_500, P95MS: 12_000},
				Wait:        Distribution{MedianMS: 60, P95MS: 900},
				FailureRate: 0.05, RetryRate: 0.5, MaxRetries: 2,
				SlowRate: 0.02, SlowFactor: 10,
				Errors: []ErrorKind{{Type: "openai.APITimeoutError", Message: "Request timed out."}},
			},
			{
				Name: "apps.users.tasks.send_welcome_email", Queue: "default", Weight: 15,
				Duration:    Distribution{MedianMS: 90, P95MS: 400},
				Wait:        Distribution{MedianMS: 120, P95MS: 2_000},
				FailureRate: 0.01, RetryRate: 1, MaxRetries: 5,
				Errors: []ErrorKind{{Type: "smtplib.SMTPServerDisconnected", Message: "Connection unexpectedly closed"}},
			},
			{
				Name: "apps.billing.tasks.sync_invoices", Queue: "default", Weight: 8,
				Duration:    Distribution{MedianMS: 1_200, P95MS: 6_000},
				Wait:        Distribution{MedianMS: 150, P95MS: 3_000},
				FailureRate: 0.12, RetryRate: 0.3, MaxRetries: 2,
				RevokeRate: 0.01, RejectRate: 0.005,
				Errors: []ErrorKind{
					{Type: "stripe.error.APIConnectionError", Message: "Could not connect to Stripe"},
					{Type: "django.db.utils.OperationalError", Message: "server closed the connection unexpectedly"},
				},
			},
			{
				Name: "apps.reports.tasks.generate_report", Queue: "reports", Weight: 3,
				Duration:    Distribution{MedianMS: 45_000, P95MS: 240_000},
				Wait:        Distribution{MedianMS: 2_000, P95MS: 30_000},
				FailureRate: 0.04, MaxRetries: 0,
				SlowRate: 0.05, SlowFactor: 4, RevokeRate: 0.02,
				Errors: []ErrorKind{{Type: "MemoryError"}},
				Tags:   TagChoices{"format": {"pdf", "csv"}},
			},
			{
				Name: "apps.core.tasks.cleanup_sessions", Queue: "default", Weight: 2,
				Duration: Distribution{MedianMS: 30, P95MS: 120},
				Wait:     Distribution{MedianMS: 100, P95MS: 1_500},
			},
		},
	}
}
