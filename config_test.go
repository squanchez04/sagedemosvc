package main

import "testing"

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name   string
		env    map[string]string
		want   Config
		wantOK bool
	}{
		{"defaults", nil, Config{Port: 8081, PoolSize: 50}, true},
		{
			"all set",
			map[string]string{"PORT": "10000", "DB_POOL_SIZE": "20", "SAGE_URL": "http://sage.test", "SAGE_LOGS_KEY": "k", "CONFIG_API_KEY": "c"},
			Config{Port: 10000, PoolSize: 20, SageURL: "http://sage.test", SageKey: "k", AdminKey: "c"},
			true,
		},
		{"pool too big", map[string]string{"DB_POOL_SIZE": "81"}, Config{}, false},
		{"not a number", map[string]string{"PORT": "abc"}, Config{}, false},
		{"url without key", map[string]string{"SAGE_URL": "http://sage.test"}, Config{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{"PORT", "DB_POOL_SIZE", "SAGE_URL", "SAGE_LOGS_KEY", "CONFIG_API_KEY"} {
				t.Setenv(name, tt.env[name])
			}
			got, err := LoadConfig()
			if (err == nil) != tt.wantOK || got != tt.want {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}
