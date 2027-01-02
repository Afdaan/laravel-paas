package config

import "testing"

func readyDuitkuConfig() *Config {
	return &Config{
		BillingEnabled:     true,
		DuitkuMerchantCode: "D0001",
		DuitkuAPIKey:       "sandbox-key",
		AppEnv:             "development",
		FrontendURL:        "https://example.com",
	}
}

func TestDuitkuReady(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
		want   bool
	}{
		{name: "all requirements met", mutate: func(*Config) {}, want: true},
		{name: "missing merchant code", mutate: func(c *Config) { c.DuitkuMerchantCode = "" }},
		{name: "missing api key", mutate: func(c *Config) { c.DuitkuAPIKey = "" }},
		{name: "production app", mutate: func(c *Config) { c.AppEnv = "production" }},
		{name: "missing frontend url", mutate: func(c *Config) { c.FrontendURL = "" }},
		{name: "non-https frontend url", mutate: func(c *Config) { c.FrontendURL = "http://example.com" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := readyDuitkuConfig()
			tt.mutate(cfg)
			if got := cfg.DuitkuReady(); got != tt.want {
				t.Fatalf("DuitkuReady() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDuitkuReadyNilConfig(t *testing.T) {
	var cfg *Config
	if cfg.DuitkuReady() {
		t.Fatal("nil config must not be ready")
	}
}

func TestSandboxEnvironmentBoundary(t *testing.T) {
	c := readyDuitkuConfig()
	c.MidtransServerKey = "SB-Mid-server-test"
	c.MidtransMerchantID = "merchant"
	for _, provider := range []string{"midtrans_sandbox", "duitku_sandbox"} {
		for _, env := range []string{"development", "production", "staging", ""} {
			c.AppEnv = env
			for _, id := range []uint{0, 1, 45} {
				if c.CanTopup(provider, id) != (env == "development" && id != 0) {
					t.Fatalf("provider=%s env=%s user=%d", provider, env, id)
				}
			}
		}
	}
	c.AppEnv = "development"
	c.MidtransServerKey = "Mid-server-test"
	if c.PaymentReady("midtrans") || c.PaymentReady("midtrans_sandbox") {
		t.Fatal("live credential accepted in development")
	}
}

func TestLegacyPaymentBootAndModeSelection(t *testing.T) {
	c := productionSecurityConfig()
	c.BillingEnabled = true
	c.BillingDeployBlockDays = 3
	c.BillingGraceDays = 7
	if err := c.ValidateProductionSecurity(); err != nil || c.PaymentReady("pakasir") {
		t.Fatal(err)
	}
	c.MidtransServerKey = "SB-Mid-server-test"
	c.MidtransMerchantID = "test"
	if c.PaymentReady("midtrans_sandbox") {
		t.Fatal("sandbox allowed in production")
	}
	if c.PaymentReady("midtrans") {
		t.Fatal("accepted sandbox key in production")
	}
	c.MidtransServerKey = "Mid-server-test"
	if !c.CanTopup("midtrans", 7) || !c.CanTopup("midtrans", 8) || c.PaymentReady("midtrans_sandbox") {
		t.Fatal("invalid production access")
	}
}
