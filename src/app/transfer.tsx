import { Redirect, router } from "expo-router";
import { useEffect } from "react";
import { StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { PrimaryButton, SecondaryButton } from "@/components/buttons";
import { Card, InfoRow } from "@/components/card";
import { Screen } from "@/components/screen";
import { usePeer } from "@/lib/peer";
import { leaveRoom } from "@/lib/room";
import { useSession } from "@/lib/session";
import { startReceiving, useReceivedFiles } from "@/lib/transfer";
import { colors, space, text } from "@/theme";

// The hub you land on once the room is open: send, receive, or close.
export default function TransferScreen() {
  const session = useSession();
  const peer = usePeer();
  const received = useReceivedFiles();
  const connected = peer.status === "open";

  useEffect(() => {
    if (connected) startReceiving();
    // The direct link dropped (laptop closed the tab, or the network changed).
    if (peer.status === "failed") {
      router.replace({ pathname: "/error", params: { code: peer.error ?? "no_connection" } });
    }
  }, [connected, peer.status, peer.error]);

  if (!session) return <Redirect href="/" />;

  function closeRoom() {
    leaveRoom();
    router.replace("/");
  }

  return (
    <Screen>
      <Brand />
      <View style={[styles.badge, !connected && styles.badgeIdle]}>
        <Text style={[styles.badgeText, !connected && styles.badgeTextIdle]}>{connected ? "✓" : "…"}</Text>
      </View>
      <Text style={styles.title}>{connected ? "You are connected" : "Not connected"}</Text>
      <Text style={styles.description}>
        {connected
          ? "Files now go straight between this phone and your laptop."
          : "There is no direct link to a laptop right now."}
      </Text>

      <Card style={styles.card}>
        <InfoRow label="Room" value={session.roomId} />
        <InfoRow
          label="Connection"
          value={connected ? "Direct and encrypted" : "Waiting"}
          tone={connected ? "success" : "default"}
          spaced
        />
      </Card>

      <View style={styles.actions}>
        <PrimaryButton label="Send a file" onPress={() => router.push("/send")} />
        <SecondaryButton
          label={received.length > 0 ? `Received files (${received.length})` : "Received files"}
          onPress={() => router.push("/received")}
        />
      </View>

      <Text style={styles.detail}>Files are not saved by GhostMesh. Close the room when you are done.</Text>
      <SecondaryButton label="Close room" onPress={closeRoom} />
    </Screen>
  );
}

const styles = StyleSheet.create({
  badge: {
    width: 68,
    height: 68,
    alignItems: "center",
    justifyContent: "center",
    borderRadius: 34,
    backgroundColor: colors.successBg,
  },
  badgeIdle: { backgroundColor: colors.border },
  badgeText: { color: colors.success, fontSize: 36, fontWeight: "700" },
  badgeTextIdle: { color: colors.muted },
  title: { ...text.title, marginTop: space.lg },
  description: { ...text.subtitle, maxWidth: 320, marginTop: space.sm, textAlign: "center" },
  card: { marginTop: space.lg },
  actions: { alignItems: "center", gap: space.xs, marginTop: space.lg },
  detail: { ...text.small, maxWidth: 300, marginTop: space.md, textAlign: "center" },
});
