# Datadog — SiteHost (manual owner setup)

Templates only. Nothing in this repo installs the agent or talks to
Datadog.

## ⚠️ Verify entitlement first

Before installing anything, the owner must verify what the Datadog
**student pack / current plan** actually includes today (host count,
log ingestion volume, process monitoring, retention) — entitlements
change and overages bill automatically. **Do not enable paid add-ons**
(APM, NPM, Database Monitoring, synthetics, extra custom metrics, log
ingestion beyond plan) without an explicit cost decision. The examples
here deliberately leave APM off and DogStatsD off.

## Files

| Example | Installs to | VM |
|---|---|---|
| `datadog.yaml.example` | `/etc/datadog-agent/datadog.yaml` | both (set `hostname` per VM) |
| `conf.d/nginx.d/conf.yaml.example` | `/etc/datadog-agent/conf.d/nginx.d/conf.yaml` | VM1 |
| `conf.d/process.d/conf.yaml.example` | `/etc/datadog-agent/conf.d/process.d/conf.yaml` | both (trim to local processes) |
| `conf.d/logs.d/conf.yaml.example` | `/etc/datadog-agent/conf.d/logs.d/conf.yaml` | both |

## Manual install sketch (owner)

1. Confirm plan/entitlement (above). Create an API key in the Datadog UI.
2. Install the agent with Datadog's official install command for Ubuntu,
   pasting the key **on the VM only** — never into this repo, chat, or
   shell history shared anywhere.
3. Copy the example configs into place, set `hostname`
   (`sitehost-vm1`/`sitehost-vm2`), fill `api_key` in `datadog.yaml`,
   `chmod 640` it (`root:dd-agent`).
4. VM1: add the localhost-only `stub_status` location for nginx
   (snippet in the nginx example header), `nginx -t`, reload.
5. `sudo usermod -aG systemd-journal dd-agent` for journal logs;
   ensure `dd-agent` can read `/var/log/nginx/sitehost-*.log`
   (group `adm` usually covers this).
6. `sudo systemctl restart datadog-agent && sudo datadog-agent status`
   and confirm both hosts appear in Datadog with `service:sitehost`.

## Suggested monitors (create manually, only within plan limits)

- Host down / no data (both VMs), disk > 80% on `/srv/sitehost`,
  memory > 90%.
- `sitehost-api` / `sitehost-publisher` process check failing.
- nginx 5xx rate spike on tenant serving; unknown-host log volume spike
  (possible scanning).
- Deployment queue depth — only if the API exposes it as a metric within
  plan; otherwise skip rather than adding a paid custom-metric path.
