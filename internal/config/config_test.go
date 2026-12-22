package config

import (
	"log/slog"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults",
			env:  map[string]string{"GOREST_DATABASE_URL": "postgres://db"},
			want: Config{DatabaseURL: "postgres://db", HTTPAddr: ":8080", LogLevel: slog.LevelInfo, SweepInterval: time.Second},
		},
		{
			name: "overrides",
			env: map[string]string{
				"GOREST_DATABASE_URL": "postgres://db",
				"GOREST_HTTP_ADDR":    ":9000",
				"GOREST_LOG_LEVEL":    "debug",

				"GOREST_SWEEP_INTERVAL": "2s",
			},
			want: Config{DatabaseURL: "postgres://db", HTTPAddr: ":9000", LogLevel: slog.LevelDebug, SweepInterval: 2 * time.Second},
		},
		{name: "missing database URL", env: map[string]string{}, wantErr: true},
		{
			name:    "bad sweep interval",
			env:     map[string]string{"GOREST_DATABASE_URL": "postgres://db", "GOREST_SWEEP_INTERVAL": "0s"},
			wantErr: true,
		},
		{
			name:    "bad log level",
			env:     map[string]string{"GOREST_DATABASE_URL": "postgres://db", "GOREST_LOG_LEVEL": "loud"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Load(func(key string) string { return tt.env[key] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("Load() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
