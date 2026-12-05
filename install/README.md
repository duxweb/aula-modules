# Installation credential

Before starting a fresh installation (or resuming one awaiting its first administrator), generate a different high-entropy token for each deployment, for example with `openssl rand -hex 32` on a trusted operator machine. Inject it as **`AULA_INSTALL_TOKEN`** into the service's environment using the deployment secret manager. Keep the same value across the database-configuration restart and on every installer instance. Do not put it in source, public configuration, logs or URLs. Give the operator the token through a private channel; there is no endpoint to retrieve it.

Open `/install` over HTTPS (or on trusted loopback). Enter the token once for database configuration and again to create the first administrator. Reloading or resuming the wizard requires re-entry. This is not an administrator password or session token.

API clients must send `Authorization: Bearer <installation-token>` on both `POST /api/admin/install/database` and `POST /api/admin/install/complete`. The JSON inputs and successful `200` response (`{"data":{"restart_required":true}}`) are unchanged. Pass the Authorization header through the reverse proxy and redact it from proxy and tracing logs. The wizard does not send the token on status checks or save it to browser storage.

An unset, empty, or incorrect token blocks both writes (`403` while installation is open); there is no default or unauthenticated fallback. To recover a lost token before completion, inject a fresh secret and restart the service. After completion the persisted installation lock closes both routes, even for the correct token. Remove the deployment secret when installation is finished; an already installed service does not need it.
