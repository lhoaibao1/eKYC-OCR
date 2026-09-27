# Installation

Status: IMPLEMENTED as a library and `backend/cmd/install`. The 1.0.1 release check installs only into a fresh directory `/opt/3rdvn-release-validation`. It was not pointed at `/opt/3rdvn-hub-demo`, `/opt/3rdvn-uat/install`, or `affhub_demo`. Production was not installed. See [RELEASE-RUNBOOK.md](RELEASE-RUNBOOK.md).

## Command

The installer reads the environment and prints only `install failed` on error. It does not print the API token.

| Variable | Meaning |
|---|---|
| `HUB_INSTALL_ROOT` | New install directory. Refused if `VERSION` already exists. |
| `DATABASE_URL` | Customer database. Ping only. The installer does not load the affiliate schema. |
| `HTTP_ADDR` | Listen address. Must be free. |
| `CONTROL_URL` | Central 3RDVN API origin. Not a GitHub URL. |
| `HUB_LICENSE_ID` | Commercial license id. |
| `HUB_API_TOKEN` | `ak_….sk_…` API license. Stored at `config/api-license` mode `0600`. |
| `HUB_DOMAIN` | Hostname for this install. |
| `HUB_VERSION` | Installed version. |
| `HUB_CHANNEL` | Installations may only register `PARTNER`. |

## Sequence

1. Reject incomplete config or a token that is not an API license.
2. Refuse an existing `VERSION`. Nothing is overwritten.
3. Ping the database. Failure is `database unavailable`.
4. Bind the port and release it. Failure is `port conflict`.
5. Write `VERSION`, `app/`, `data/`, and `config/api-license`.
6. `POST /api/v1/open/instance/register` with the bearer token.
7. On any failure after the directory is created, delete that root.

The installer does not contain a signing private key, a Control password, another customer's data, or a default production password. The only secret it writes is the customer's own API token, in the install root, mode `0600`.

## Not implemented

Operating-system packages, a graphical installer, systemd unit install, automatic schema migration, and unattended fleet rollout. The customer database schema is still the responsibility of the release's migration procedure, which the updater will not run by itself.

## Real UAT

The installer was run only against the UAT API. It registered `/opt/3rdvn-uat/partner-install` on channel PARTNER, wrote `config/api-license` mode `0600`, and did not write the signing key. A second run printed `install failed` and left `VERSION`. No PARTNER package was published.

`/opt/3rdvn-hub-demo` is not on this host. `affhub_demo` was not used. UAT data is `3rdvn_affiliate_saas_uat`. `3rdvn_affiliate_saas_dev` stayed on migrations `0001` through `0004`.

