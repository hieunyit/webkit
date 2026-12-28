# Redis

Redis is a standard part of every deployment: `serve` refuses to start without `WEBKIT_REDIS_URL`. It holds the session and permission cache for read requests (measurements: docs/PERF.md) and the rate limit counters shared between pods. PostgreSQL stays the source of truth, so a Redis failure makes the app slower but does not stop it. The commands `migrate`, `partitions` and `create-admin` do not need Redis. Reasons and limits: docs/adr/ADR-redis.md.

## On a development machine
`docker compose up -d` already includes Redis (it listens on `127.0.0.1:6379` only, without a password). Set `WEBKIT_REDIS_URL=redis://localhost:6379/0` and start the server.

## Deployment
1. Set `WEBKIT_REDIS_URL` for **every app pod**. Production requires TLS: `rediss://user:password@host:6380/0`.
2. Helm: add the `WEBKIT_REDIS_URL` key to the app Secret, then set the network path to your Redis server (the default opens `10.0.0.0/8` on port 6379):
   ```yaml
   networkPolicy:
     egress:
       redis: { enabled: true, cidrs: [10.1.2.3/32], port: 6380 }
   ```
3. `WEBKIT_KEYS_CSRF` is required (shared by every pod). Without it the cache turns itself off and the app logs a warning.

| Configuration key | Default | Meaning |
|---|---|---|
| `redis.prefix` | `wk:<app.name>:<app.deploy_env>:` | Prefix of every key. Two deployments that share a Redis must use different prefixes |
| `redis.principal_cache` | `true` | Session and permission cache for read requests. Set `false` to turn off only this part |
| `limits.rate_limit_store` | `redis` | Where the rate limits of search, import/export, client-errors, SSO and bulk-read row counts are kept. `postgres` counts in `core.rate_limits`; `memory` counts per pod |

## The Redis server
- Tested with Redis 7.2. Use one endpoint with failover. **Redis Cluster is not supported.**
- `maxmemory-policy volatile-ttl`. Persistence is not needed: losing the data only slows the app down for a few seconds.
- A dedicated user with only the permissions it needs:
  ```
  ACL SETUSER webkit on >PASSWORD resetkeys ~wk:webkit:production:* resetchannels -@all +ping +hello +client|setinfo +select +get +mget +set +del +sadd +smembers +pexpire +pttl +incrby +eval +evalsha +xgroup|create +xadd +xreadgroup +xautoclaim +xack +xdel
  ```
  The `x*` commands belong to the background job queue (the Redis Stream carries only job ids; job state and data stay in PostgreSQL).
  The `TestRedis_DocumentedACL*` tests check that this ACL line covers every command the app uses: when you add a command, change this line too.

## Permission delay
Locking an account, signing out, or changing a role or group takes effect on the very next request, because the cache is cleared when the transaction commits. Write requests and `/auth/*` always read PostgreSQL.

Read requests can lag by **at most 5 seconds** when:
- Redis does not answer at the moment the cache must be cleared;
- data was changed outside the app, for example with `psql` or by a migrate job;
- a permission or a membership has just expired by date.

## When Redis is down
The app keeps running, can still start, and reads and counts through PostgreSQL (counters restart from 0). The `WebkitRedisFailing` alert fires after 10 minutes of continuous errors.
- Watch `webkit_redis_errors_total{op}`, `webkit_redis_operation_duration_seconds{op}` and `webkit_principal_cache_total{result}`.
- `result="invalidation_lost"` counts the cache invalidations that did not reach Redis.
- To move to another Redis server, change `WEBKIT_REDIS_URL` and roll out. There is no data to migrate.
