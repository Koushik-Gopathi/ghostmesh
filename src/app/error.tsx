import { router, useLocalSearchParams } from "expo-router";
import { StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { PrimaryButton, SecondaryButton } from "@/components/buttons";
import { Card, InfoRow } from "@/components/card";
import { Screen } from "@/components/screen";
import { errorInfo, isErrorCode } from "@/lib/errors";
import { leaveRoom } from "@/lib/room";
import { getLastFailure } from "@/lib/signaling";
import { colors, space, text } from "@/theme";

// One screen for every failure. Open it with:
//   router.replace({ pathname: "/error", params: { code: "room_full" } })
export default function ErrorScreen() {
  const { code } = useLocalSearchParams<{ code?: string }>();
  const info = errorInfo[isErrorCode(code) ? code : "no_connection"];
  // The plain facts, so the cause can be found without guessing: what the
  // phone read from the QR, which server it asked, and what the server said.
  const detail = getLastFailure();

  function goHome() {
    leaveRoom();
    router.replace("/");
  }

  return (
    <Screen scroll>
      <Brand />
      <View style={styles.badge}>
        <Text style={styles.icon}>{info.icon}</Text>
      </View>
      <Text style={styles.title}>{info.title}</Text>
      <Text style={styles.message}>{info.message}</Text>

      {detail ? (
        <Card style={styles.details}>
          <InfoRow label="Room ID read from the QR" value={detail.room ?? "none"} />
          <InfoRow label="Server asked" value={detail.server} spaced />
          <InfoRow label="Server said" value={detail.reason} spaced />
        </Card>
      ) : null}

      {info.retryLabel ? (
        <View style={styles.actions}>
          <PrimaryButton label={info.retryLabel} onPress={() => router.replace("/scanner")} />
        </View>
      ) : null}
      <SecondaryButton label="Go home" onPress={goHome} />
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
    backgroundColor: colors.dangerBg,
  },
  icon: { fontSize: 32 },
  title: { ...text.title, marginTop: space.lg, textAlign: "center" },
  message: { ...text.subtitle, maxWidth: 320, marginTop: space.sm, textAlign: "center" },
  details: { marginTop: space.lg },
  actions: { marginTop: space.lg },
});
