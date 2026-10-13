import { Redirect, router } from "expo-router";
import { useEffect } from "react";
import { ActivityIndicator, StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { Screen } from "@/components/screen";
import { startPeer, usePeer } from "@/lib/peer";
import { useSession } from "@/lib/session";
import { useSignaling } from "@/lib/signaling";
import { startReceiving } from "@/lib/transfer";
import { colors, radius, space, text } from "@/theme";

const STEP_TEXT = {
  idle: "Looking for a direct connection",
  waiting: "In the room · waiting for your laptop",
  connecting: "Finding a direct path",
  open: "Connected",
  failed: "Couldn't connect",
} as const;

export default function ConnectionScreen() {
  const session = useSession();
  const signaling = useSignaling();
  const peer = usePeer();
  const inRoom = Boolean(session) && signaling.status === "joined";

  // REAL: once the server has let us in, start the direct WebRTC link.
  useEffect(() => {
    if (inRoom) startPeer();
  }, [inRoom]);

  useEffect(() => {
    if (!session) return;

    if (peer.status === "open") {
      startReceiving();
      router.replace("/transfer");
      return;
    }
    if (peer.status === "failed") {
      router.replace({ pathname: "/error", params: { code: peer.error ?? "no_connection" } });
      return;
    }
    // The server or the network dropped before the direct link was up.
    if (signaling.status === "failed") {
      router.replace({ pathname: "/error", params: { code: signaling.error ?? "no_connection" } });
    }
  }, [session, peer.status, peer.error, signaling.status, signaling.error]);

  if (!session) return <Redirect href="/" />;

  return (
    <Screen>
      <Brand />
      <ActivityIndicator size="large" color={colors.brand} />
      <Text style={styles.title}>Connecting to your laptop</Text>
      <Text style={styles.description}>Introducing both devices securely.</Text>
      <View style={styles.pill}>
        <View style={styles.dot} />
        <Text style={styles.pillText}>{STEP_TEXT[peer.status]}</Text>
      </View>
      <Text style={styles.detail}>This can take up to half a minute on a slow network.</Text>
    </Screen>
  );
}

const styles = StyleSheet.create({
  title: { ...text.title, fontSize: 22, marginTop: space.lg, textAlign: "center" },
  description: { ...text.subtitle, marginTop: space.sm },
  pill: {
    flexDirection: "row",
    alignItems: "center",
    gap: space.xs,
    marginTop: space.lg,
    paddingHorizontal: space.md,
    paddingVertical: space.sm,
    borderRadius: radius.lg,
    backgroundColor: colors.infoBg,
  },
  dot: { width: 8, height: 8, borderRadius: 4, backgroundColor: colors.brand },
  pillText: { color: colors.infoText, fontSize: 14, fontWeight: "600" },
  detail: { ...text.small, maxWidth: 300, marginTop: space.lg, textAlign: "center" },
});
