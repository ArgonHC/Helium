# Monitoring

## In the admin panel

**Administration › Overview** shows live load, resources and a **status**
list that is updated every minute:

| Check | Warns when |
|---|---|
| Database | PostgreSQL is not reachable |
| Redis | Redis is not reachable |
| Disk space | Little free space is left |
| Backups | No backup exists yet, or the last automatic backup or off-site copy failed |
| Updates | A new release is available, or update checks are off or failing |
| Metrics | Shows whether the Prometheus endpoint is on |

Warnings link to the page where you fix them.

## Health check

`GET https://<domain>/api/health` answers `200` when the database and Redis
are reachable and `503` otherwise. Use it for uptime monitors such as Uptime
Kuma, UptimeRobot or Healthchecks:

```bash
curl -fsS https://chat.example.com/api/health
```

## Prometheus metrics

Helium serves metrics in the Prometheus format at `https://<domain>/metrics`
once a token is set:

1. Generate a token (at least 24 characters) and add it to `.env`:

   ```bash
   echo "HELIUM_METRICS_TOKEN=$(openssl rand -hex 32)" | sudo tee -a /opt/helium/.env
   cd /opt/helium && sudo docker compose up -d
   ```

2. Scrape it with the token as bearer credential:

   ```yaml
   # prometheus.yml
   scrape_configs:
     - job_name: helium
       scheme: https
       metrics_path: /metrics
       authorization:
         credentials: <HELIUM_METRICS_TOKEN>
       static_configs:
         - targets: ["chat.example.com"]
   ```

Without the token the endpoint does not exist (404); a wrong token gets 401.

### Metrics

| Metric | Meaning |
|---|---|
| `helium_build_info{version,commit,go_version}` | Always 1; labels carry the version |
| `helium_online_users`, `helium_websocket_connections` | Users online, open connections |
| `helium_users` | Registered accounts |
| `helium_messages_sent_total` | Messages sent since start |
| `helium_voice_rooms`, `helium_voice_participants`, `helium_video_tracks` | Voice and video load |
| `helium_media_received_bytes_total`, `helium_media_sent_bytes_total` | Media traffic |
| `helium_http_requests_total{code}`, `helium_http_request_duration_seconds` | HTTP requests by status class and duration |
| `helium_db_pool_connections{state}`, `helium_db_pool_max_connections`, `helium_db_pool_acquires_total` | Database connection pool |
| `helium_uploads_bytes` | Size of stored files |
| `helium_disk_size_bytes`, `helium_disk_free_bytes` | Disk of the data directory |
| `helium_backup_last_success_timestamp_seconds` | Newest complete backup (0 if none) |
| `helium_backup_schedule_enabled`, `helium_backup_schedule_failing` | Automatic backups on; last run or upload failed |
| `helium_backup_last_upload_timestamp_seconds` | Last successful off-site copy |
| `helium_update_available` | A newer release exists |
| `go_goroutines`, `go_memstats_*`, `go_gc_cycles_total`, `process_start_time_seconds` | Go runtime and process |

### Alert ideas

```yaml
groups:
  - name: helium
    rules:
      - alert: HeliumDown
        expr: up{job="helium"} == 0
        for: 5m
      - alert: HeliumDiskAlmostFull
        expr: helium_disk_free_bytes / helium_disk_size_bytes < 0.1
        for: 15m
      - alert: HeliumBackupTooOld
        expr: time() - helium_backup_last_success_timestamp_seconds > 2 * 86400
      - alert: HeliumBackupFailing
        expr: helium_backup_schedule_failing == 1
      - alert: HeliumUpdateAvailable
        expr: helium_update_available == 1
        for: 1d
```

## Logs

```bash
cd /opt/helium
sudo docker compose logs --tail 200 server     # Helium server (JSON lines)
sudo docker compose logs --tail 200 caddy      # certificates, HTTP
sudo docker compose logs -f                    # all services, live
```

`HELIUM_LOG_LEVEL=debug` in `.env` makes the server log more details.
