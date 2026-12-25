# Iglo Games for Android

Use JDK 17, Android SDK 36 and build tools 36.0.0. Set JAVA_HOME and ANDROID_HOME.

```sh
./gradlew :app:testDebugUnitTest :app:lintDebug :app:assembleDebug :app:assembleRelease
./check-logs.sh
```

Unit tests use a loopback HTTPS server. The test worker creates keys in memory.
Release signing uses the same four Gradle properties as Iglo Music. A missing
property leaves the release unsigned. Keep signing material outside the repo.

M4 supplies the launcher activity in `ui.MainActivity` and the Moonlight handoff.
Run network and storage calls on an IO dispatcher. Pass QR or manual JSON to
`Setup.parse`. Call `SettingsStore.testAndSave` to check the connection and
encrypt the setup as one record. Keep a client per setup and a pager per
search. Each call to `loadNext` returns the full list so a stale cursor can
replace earlier results.

Read `LaunchRepository.active()` on startup. Use the saved app name and setup
Moonlight fields for resume. Call `release()` on a failed handoff or an explicit
quit. Returning to the activity leaves the launch intact.
