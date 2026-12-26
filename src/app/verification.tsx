import { Redirect, router } from "expo-router";
import { useEffect } from "react";
import { ActivityIndicator, StyleSheet, Text } from "react-native";

import { Brand } from "@/components/brand";
import { Screen } from "@/components/screen";
import { useSession } from "@/lib/session";
import { joinRoom, useSignaling } from "@/lib/signaling";
import { colors, space, text } from "@/theme";

const STATUS_TEXT = {
  idle: "Getting ready",
  connecting: "Reaching the GhostMesh server",
  joining: "Asking the server to let you in",
  proving: "Proving you're inside the area, on this phone",
  joined: "You're in the room",
  failed: "Something went wrong",
} as const;

export default function VerificationScreen() {
  const session = useSession();
  const { status, error } = useSignaling();
  const roomId = session?.roomId;

  // REAL: open the socket and ask the Go server to let us into the room.
  useEffect(() => {
    if (roomId) joinRoom(roomId);
  }, [roomId]);

  useEffect(() => {
    if (status === "joined") router.replace("/connection");
    if (status === "failed" && error) router.replace({ pathname: "/error", params: { code: error } });
  }, [status, error]);

  // Opened without scanning a QR (e.g. after an app reload): start over.
  if (!session) return <Redirect href="/" />;

  return (
    <Screen>
      <Brand />
      <ActivityIndicator size="large" color={colors.brand} />
      <Text style={styles.title}>Joining the room</Text>
      <Text style={styles.description}>
        {status === "proving"
          ? "This room only opens inside a set area. Your phone proves it is inside without sending where you are."
          : "Connecting you to the room from the QR code."}
      </Text>
      <Text style={styles.detail}>{STATUS_TEXT[status]}…</Text>
    </Screen>
  );
}

const styles = StyleSheet.create({
  title: { ...text.title, fontSize: 22, marginTop: space.lg, textAlign: "center" },
  description: { ...text.subtitle, maxWidth: 320, marginTop: space.sm, textAlign: "center" },
  detail: { ...text.label, marginTop: space.lg },
});
