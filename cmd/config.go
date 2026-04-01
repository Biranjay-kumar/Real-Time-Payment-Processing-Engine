package main

import (
	"strconv"
	"time"
)

// Config holds all application configuration
type Config struct {
	Server    ServerConfig
	Database  DatabaseConfig
	Redis     RedisConfig
	Auth      AuthConfig
	Worker    WorkerConfig
	RateLimit RateLimitConfig
}

// ServerConfig holds HTTP server configuration
type ServerConfig struct {
	Addr         string
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	IdleTimeout  time.Duration
}

// DatabaseConfig holds database configuration
type DatabaseConfig struct {
	URL string
}

// RedisConfig holds Redis configuration
type RedisConfig struct {
	Addr     string
	Password string
	DB       int
}

// AuthConfig holds authentication configuration
type AuthConfig struct {
	JWTSecret string
}

// WorkerConfig holds worker pool configuration
type WorkerConfig struct {
	Concurrency int
}

// RateLimitConfig holds rate limiting configuration
type RateLimitConfig struct {
	Limit  int
	Window time.Duration
}

// LoadConfig loads configuration from environment variables
func LoadConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Addr:         getenv("HTTP_ADDR", ":8080"),
			ReadTimeout:  10 * time.Second,
			WriteTimeout: 30 * time.Second,
			IdleTimeout:  60 * time.Second,
		},
		Database: DatabaseConfig{
			URL: getenv("POSTGRES_URL", "postgres://postgres:admin@localhost:5432/payment_db?sslmode=disable"),
		},
		Redis: RedisConfig{
			Addr:     getenv("REDIS_ADDR", "localhost:6379"),
			Password: getenv("REDIS_PASSWORD", ""),
			DB:       0,
		},
		Auth: AuthConfig{
			JWTSecret: getenv("JWT_SECRET", "change-me-in-production-32chars!"),
		},
		Worker: WorkerConfig{
			Concurrency: func() int {
				v, _ := strconv.Atoi(getenv("WORKER_CONCURRENCY", "5"))
				return v
			}(),
		},
		RateLimit: RateLimitConfig{
			Limit: func() int {
				v, _ := strconv.Atoi(getenv("RATE_LIMIT", "100"))
				return v
			}(),
			Window: time.Minute,
		},
	}
}
