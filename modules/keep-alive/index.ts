import { requireOptionalNativeModule } from "expo-modules-core";

// The Android foreground service in ./android. Missing (null) in tests, in
// Expo Go and on iPhone, where these calls do nothing.
type KeepAliveNative = { start(title: string, text: string): void; stop(): void };

export const KeepAliveNative = requireOptionalNativeModule<KeepAliveNative>("GhostmeshKeepAlive");
