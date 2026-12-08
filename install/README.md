# Install Module

The `install` module provides the standalone `/install` first-run setup wizard (`POST /api/admin/install/database` and `POST /api/admin/install/complete`).

Installation state is tracked by `config/database.toml` and `storage/install.lock`:
- **Unconfigured**: neither file exists — Step 1 configures and verifies the database.
- **Installing**: `config/database.toml` exists without `storage/install.lock` — Step 2 creates the initial administrator account.
- **Ready**: both files exist — `/install` redirects to `/admin` and all installer write endpoints return `404`.
