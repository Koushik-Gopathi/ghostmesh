import { Stack } from "expo-router";
import { StatusBar } from "expo-status-bar";

import { ProverHost } from "@/components/prover-host";
import { startKeepAlive } from "@/lib/keep-alive";

// Keep GhostMesh running in the background while a room is open.
startKeepAlive();

// GhostMesh is a step-by-step flow (home → scan → verify → connect → transfer),
// so screens stack like cards instead of living in tabs.
export default function RootLayout() {
  return (
    <>
      <StatusBar style="dark" />
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: "#f8fafc" } }}>
        <Stack.Screen name="scanner" options={{ animation: "fade" }} />
      </Stack>
      {/* Hidden: runs the location prover when a room asks for a proof. */}
      <ProverHost />
    </>
  );
}
