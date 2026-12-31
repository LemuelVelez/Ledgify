# Welcome to your Expo app 👋

This is an [Expo](https://expo.dev) project created with [`create-expo-app`](https://www.npmjs.com/package/create-expo-app).

## Get started

1. Install dependencies

   ```bash
   npm install
   ```

2. Start the app

   ```bash
   npx expo start
   ```

In the output, you'll find options to open the app in a

- [development build](https://docs.expo.dev/develop/development-builds/introduction/)
- [Android emulator](https://docs.expo.dev/workflow/android-studio-emulator/)
- [iOS simulator](https://docs.expo.dev/workflow/ios-simulator/)
- [Expo Go](https://expo.dev/go), a limited sandbox for trying out app development with Expo

You can start developing by editing the files inside the **app** directory. This project uses [file-based routing](https://docs.expo.dev/router/introduction).

## Backend (phase 1)

Install Go 1.23 or newer and PostgreSQL. From `backend/`, copy `.env.example` to `.env` and replace the example values with your own settings. Set up the database named in `DATABASE_URL` before running:

```bash
cd backend
cp .env.example .env
# Edit .env and start PostgreSQL before continuing.
go mod tidy
go run ./migrate
go run ./seeder
go run ./cmd/api
```

Use `go run ./migrate status` to list migrations, and `go run ./migrate down` to roll back the last migration after confirmation. Never roll back a production database without a backup. Production database connections require `sslmode=verify-full`; terminate HTTPS at a trusted reverse proxy.

For the Expo app, copy the root `.env.example` to `.env`, set `EXPO_PUBLIC_API_URL` to the reachable backend origin, and run `npm install` then `npx expo start`. On a physical device, localhost refers to the phone, not your development machine.

The first administrator signs in with the configured bootstrap credentials and must change their temporary password. Authentication is connected to the API, but the ledger, payment and sync features are not connected yet. The app currently retains sessions only in memory; local financial edits are disabled. Do not deploy this intermediate phase for real school collections.

## Learn more

To learn more about developing your project with Expo, look at the following resources:

- [Expo documentation](https://docs.expo.dev/): Learn fundamentals, or go into advanced topics with our [guides](https://docs.expo.dev/guides).
- [Learn Expo tutorial](https://docs.expo.dev/tutorial/introduction/): Follow a step-by-step tutorial where you'll create a project that runs on Android, iOS, and the web.

## Join the community

Join our community of developers creating universal apps.

- [Expo on GitHub](https://github.com/expo/expo): View our open source platform and contribute.
- [Discord community](https://chat.expo.dev): Chat with Expo users and ask questions.
# Ledgify
