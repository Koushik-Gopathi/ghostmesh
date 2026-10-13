import { BarcodeScanningResult, CameraView, useCameraPermissions } from "expo-camera";
import { router } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { useRef, useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { goBack } from "@/lib/navigation";
import { Brand } from "@/components/brand";
import { PrimaryButton, SecondaryButton } from "@/components/buttons";
import { Screen } from "@/components/screen";
import { parseRoomLink } from "@/lib/room-link";
import { startSession } from "@/lib/session";
import { disconnect } from "@/lib/signaling";
import { colors, radius, space, text } from "@/theme";

export default function ScannerScreen() {
  const [permission, requestPermission] = useCameraPermissions();
  const [error, setError] = useState<string | null>(null);
  // The camera reports the same QR many times per second. A ref (not state)
  // blocks repeats immediately, before React has a chance to re-render.
  const handled = useRef(false);

  function handleScan({ data }: BarcodeScanningResult) {
    if (handled.current) return;
    handled.current = true;

    const link = parseRoomLink(data);
    if (!link) {
      setError("This isn't a GhostMesh code. Scan the QR shown on the laptop.");
      setTimeout(() => {
        handled.current = false;
      }, 2000);
      return;
    }

    // Only the in-memory session gets the secret. Nothing goes into the route.
    disconnect(); // clear any failed attempt before starting a new one
    startSession(link);
    router.replace("/verification");
  }

  if (!permission) {
    return <PermissionScreen message="Preparing camera…" />;
  }

  if (!permission.granted) {
    return (
      <PermissionScreen
        message="Camera access is needed to scan the QR code from your laptop."
        actionLabel="Allow camera access"
        onAction={() => {
          // Asked once and denied forever? Send them to the explanation screen.
          requestPermission().then((result) => {
            if (!result.granted && !result.canAskAgain) {
              router.replace({ pathname: "/error", params: { code: "camera_blocked" } });
            }
          });
        }}
      />
    );
  }

  return (
    <View style={styles.container}>
      <StatusBar style="light" />
      <CameraView
        style={StyleSheet.absoluteFill}
        facing="back"
        barcodeScannerSettings={{ barcodeTypes: ["qr"] }}
        onBarcodeScanned={handleScan}
      />
      <View style={styles.overlay}>
        <Text style={styles.title}>Scan the laptop QR code</Text>
        <View style={styles.scanFrame} />
        {error ? (
          <Text style={styles.errorText}>{error}</Text>
        ) : (
          <Text style={styles.helpText}>Point your camera at the code shown on GhostMesh Web.</Text>
        )}
        <SecondaryButton label="Cancel" onPress={() => goBack()} />
      </View>
    </View>
  );
}

function PermissionScreen({
  message,
  actionLabel,
  onAction,
}: {
  message: string;
  actionLabel?: string;
  onAction?: () => void;
}) {
  return (
    <Screen>
      <Brand />
      <Text style={styles.statusMessage}>{message}</Text>
      {actionLabel && onAction ? (
        <View style={styles.statusAction}>
          <PrimaryButton label={actionLabel} onPress={onAction} />
        </View>
      ) : null}
      <SecondaryButton label="Cancel" onPress={() => goBack()} />
    </Screen>
  );
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: colors.cameraBg },
  overlay: { flex: 1, alignItems: "center", justifyContent: "space-between", padding: space.xl, paddingTop: 80 },
  title: { color: "#ffffff", fontSize: 24, fontWeight: "700", textAlign: "center" },
  scanFrame: { width: 250, height: 250, borderWidth: 3, borderColor: "#60a5fa", borderRadius: radius.lg },
  helpText: { maxWidth: 300, color: "#e2e8f0", fontSize: 15, lineHeight: 22, textAlign: "center" },
  errorText: {
    maxWidth: 300,
    paddingHorizontal: space.md,
    paddingVertical: space.sm,
    borderRadius: radius.sm,
    overflow: "hidden",
    backgroundColor: "#7f1d1d",
    color: colors.dangerBg,
    fontSize: 15,
    lineHeight: 22,
    textAlign: "center",
  },
  statusMessage: { ...text.title, fontSize: 20, maxWidth: 320, textAlign: "center" },
  statusAction: { marginTop: space.lg },
});
