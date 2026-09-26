// Package cache is the Redis boundary. The foundation phase does not connect
// to Redis. Usage counters and sessions live in PostgreSQL so correctness does
// not depend on a cache.
package cache
