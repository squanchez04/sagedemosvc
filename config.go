package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

const maxPoolSize = 80 // the database can't take more connections than this

// Config is the settings, read from environment variables.
type Config struct {
	Port     int    // PORT
	PoolSize int    // DB_POOL_SIZE
	SageURL  string // SAGE_URL, empty means "only print the logs"
	SageKey  string // SAGE_LOGS_KEY, the same value as LOGS_API_KEY in Sage
	AdminKey string // CONFIG_API_KEY, needed to call PUT /config; empty turns it off
}

func LoadConfig() (Config, error) {
	port, err := intEnv("PORT", 8081, 65535)
	if err != nil {
		return Config{}, err
	}
	poolSize, err := intEnv("DB_POOL_SIZE", 20, maxPoolSize)
	if err != nil {
		return Config{}, err
	}
	c := Config{
		Port:     port,
		PoolSize: poolSize,
		SageURL:  os.Getenv("SAGE_URL"),
		SageKey:  os.Getenv("SAGE_LOGS_KEY"),
		AdminKey: os.Getenv("CONFIG_API_KEY"),
	}
	if c.SageURL != "" && c.SageKey == "" {
		return Config{}, errors.New("SAGE_URL is set, so SAGE_LOGS_KEY is needed too")
	}
	return c, nil
}

// intEnv reads a number from 1 to max, or uses fallback if name isn't set.
func intEnv(name string, fallback, max int) (int, error) {
	text := os.Getenv(name)
	if text == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || n > max {
		return 0, fmt.Errorf("%s must be a number from 1 to %d, got %q", name, max, text)
	}
	return n, nil
}
