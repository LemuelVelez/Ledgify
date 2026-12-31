# Ledgify

Expo SDK 54 / React Native 0.81 mobile application and Go/PostgreSQL backend for Jewels Christian Baptist School Inc.

## Current implementation

Phases 1–6 add database migrations, administrator bootstrap, authentication, ledger operations, PayMongo checkout and commission accounting, SMS/email notifications, OTP and payout operations. Provider-specific payout institution fields and e-wallet account formats still require confirmation. The offline synchronization API, mobile API client, SQLCipher cache and conflict resolution are now integrated. End-to-end encryption and the full checkout, payout and notification screens remain incomplete. Do not deploy this intermediate revision for real collections.

## Environment and local development

There is exactly one environment file: `.env` at the repository root. Copy the root template and replace server-side example values. Do not commit `.env` or create `backend/.env`.

```bash
cp .env.example .env
```

Start an independently managed PostgreSQL database before running the following commands from the repository root (Go 1.23 or later). The checked-in `go.work` resolves the local `migrate` and `seed` command modules; do not set `GOWORK=off` for these root commands. For local development, set `APP_ENV=development`, point `DATABASE_URL` at the local database, and use the actual local API address for `PUBLIC_API_URL` and `EXPO_PUBLIC_API_URL` (a LAN IP rather than localhost on a physical phone). Add `http://localhost:8081` to the exact CORS origin list if using Expo web locally. For production, use HTTPS and a certificate-verified PostgreSQL connection (`sslmode=verify-full`). Real environment variables override the root file.

```bash
go run migrate
go run seed
go run ./backend/cmd/api
```

Migration status: `go run migrate status`. Roll back the most recent migration: `go run migrate down` (interactive confirmation; back up first). Seeding is idempotent and does not reset existing passwords. The first admin must change their temporary password before accessing ledger routes.

From the repository root in a separate terminal:

```bash
npx expo install expo-sqlite expo-secure-store expo-crypto expo-network expo-dev-client
npx expo start --dev-client
```

## Coolify: one API container, external PostgreSQL

- Create PostgreSQL as a separate resource in Coolify. Configure its TLS certificate and connection URL, and grant the API container network access. Use the reachable internal database hostname and ensure the certificate matches it. No PostgreSQL or Redis service is included in the API image.
- Create one Dockerfile-based application from this repository. Set base directory `/`, Dockerfile `/Dockerfile`, port `8080`, and the sole public domain `https://ledgify.jrmsu-tc.tech`. Enable the reverse proxy's HTTPS certificate and HTTP-to-HTTPS redirect. The API listens on HTTP internally; do not expose it directly to the internet.
- Enter the root `.env.example` settings in Coolify's runtime environment, replacing the required placeholders. Set `PUBLIC_API_URL=https://ledgify.jrmsu-tc.tech`, `APP_ENV=production`, `PORT=8080`, and a valid external `DATABASE_URL`. Keep signing/encryption secrets stable across deployments. Never pass server secrets as Docker build arguments.
- The image contains `migrate`, `seeder` and `api`. The entrypoint executes migrations, then seeding, then replaces itself with the API process. If either database command fails, the API does not start. The API itself only checks schema/bootstrap readiness.
- Use `/healthz` for the health check. The optional root Compose file also starts only one API container; it never creates a database.

The same public backend origin is used for Expo and payment/SMS webhook callbacks. Keep the integration in its test environment until the remaining phases and deployment validation are complete.

## Expo / EAS deployment

Use the existing Expo project on expo.dev. All EAS build profiles set `EXPO_PUBLIC_API_URL=https://ledgify.jrmsu-tc.tech`. Do not upload the root `.env` or server secrets to Expo or configure them in EAS. The `.easignore` excludes the backend and all environment files. Expo only needs the public API URL.

Install the SDK 54 native dependencies using `npx expo install expo-sqlite expo-secure-store expo-crypto expo-network expo-dev-client`. This updates the npm lockfile through the package manager. SQLCipher requires a development build and does not work in Expo Go. Use `eas build --profile development --platform android` (or `--platform ios`), install the build, then run `npx expo start --dev-client`. Rebuild whenever the native config changes.

## Offline synchronization

Native devices maintain a SQLCipher database keyed using SecureStore. First login and password changes require internet. Cached sessions can be used for up to seven days since successful authentication with the API. Cash payments, fee and member writes, and reminder requests are queued with UUID operation IDs; the server makes the final authorization decision. Temporary offline payment references are replaced with official receipts after sync. Only one pending change per fee or member is allowed until that change synchronizes or its conflict is resolved. This prevents conflicting edits of the same base version from being silently merged. Temporary member passwords are stored only in the encrypted native outbox until the operation is applied or explicitly discarded. Web uses an in-memory cache and requires internet; do not close a browser tab while a retry is pending. The header shows connection state, unresolved changes and a link to the sync screen. Pull to refresh or use Sync now. Sign-out requires server revocation when a session exists, and unsynchronized changes are retained unless the user explicitly discards them. Online payment, payout and private-record encryption screens are still pending.

## API routes implemented in phases 1–2

All ledger routes require a bearer token and a completed password change. Lists accept `limit` (1–500, default 100) and `offset`. Balances and dashboard accept `periodYear` and `periodMonth` together; omission selects the current Asia/Manila period. All money is in integer centavos at the API boundary.

- `GET /healthz`
- `POST /v1/auth/login`, `/v1/auth/refresh`, `/v1/auth/logout`, `/v1/auth/change-password`; `GET /v1/me`
- `GET|POST /v1/fees`, `GET|PUT /v1/fees/{id}`, `POST /v1/fees/{id}/deactivate`
- `GET|POST /v1/members`, `GET|PUT /v1/members/{id}`, `POST /v1/members/{id}/deactivate`
- `GET|POST /v1/payments`, `GET /v1/payments/{id}`, `POST /v1/payments/{id}/void`
- `GET /v1/balances`, `GET /v1/dashboard`, `GET /v1/audit-logs`

Updates and deactivations require the current record version. A cash payment requires a unique client operation UUID. Overpayments are retained and audited; voids require a reason and cannot be edited or deleted. A ledger void is an accounting operation, not a provider refund. Payment receipt and contact-change jobs are persisted for the backend notification worker.

## Private records and encryption recovery

Install the mobile encryption dependencies from the repository root:

```bash
npm install tweetnacl@1.0.3 @noble/hashes@1.8.0 base64-js@1.5.1
```

In the native app, open **Private records & recovery**. Each account creates its own X25519 identity. Choose a separate, high-entropy recovery passphrase (at least 16 characters); store it safely outside Ledgify. The app uses scrypt (N=32768, r=8, p=3) and authenticated secretbox encryption for the private-key backup. The server receives only the public key and encrypted backup. Signing out or switching accounts removes the local identity key; restore it with the recovery passphrase after signing in again. Do not sign out without a usable recovery passphrase. Losing both the device key and passphrase prevents recovery.

Private payer profiles and payment notes use a fresh random secretbox key and nonce per version, with authenticated box wrapping for the enrolled payer and active enrolled staff. Use the recovery screen to enroll or recover a key and open a synced payer or payment record. New readers cannot decrypt existing records until a current reader re-encrypts them. Admin devices check for stale recipient sets on foreground and once per minute while online; **Update reader access now** also runs this process. If a record cannot be opened by the current admin, an existing authorized reader must reopen and save it with current recipients. Removal revokes server access immediately, but cannot erase previously obtained plaintext or keys; re-encryption protects new versions. The server is trusted to publish the correct public-key directory; this implementation does not provide independent key verification or protection from a malicious directory.

Private editing and key recovery require an online native app, and private plaintext is never placed in the offline ledger, outbox, or server logs. The browser build does not enable private key operations. Amounts, account identifiers, phone numbers used for SMS, and transfer data must remain available to the backend for processing; they are not end-to-end encrypted. Server-side AES-GCM protects stored phone numbers and payout account numbers separately.
