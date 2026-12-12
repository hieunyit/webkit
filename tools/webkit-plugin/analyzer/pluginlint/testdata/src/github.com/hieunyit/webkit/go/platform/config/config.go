// Package config is a stub of the framework config package (analyzer fixture).
package config

type DB struct{ URL, MigrateURL string }

type Config struct{ DB DB }

func MustLoad() *Config { return &Config{} }
