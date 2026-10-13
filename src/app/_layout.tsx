import { Stack } from "expo-router";
import { StatusBar } from "expo-status-bar";

// GhostMesh is a step-by-step flow (home → scan → verify → connect → transfer),
// so screens stack like cards instead of living in tabs.
export default function RootLayout() {
  return (
    <>
      <StatusBar style="dark" />
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: "#f8fafc" } }}>
        <Stack.Screen name="scanner" options={{ animation: "fade" }} />
      </Stack>
    </>
  );
}
