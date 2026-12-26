import { requireOptionalNativeModule } from "expo";

// The Android foreground service in ./android. Missing (null) in tests, in
// Expo Go and on iPhone, where these calls do nothing.
type KeepAliveModule = { start(title: string, text: string): void; stop(): void };

export const KeepAliveNative = requireOptionalNativeModule<KeepAliveModule>("GhostmeshKeepAlive");
