import { router, useLocalSearchParams } from "expo-router";
import { StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { PrimaryButton, SecondaryButton } from "@/components/buttons";
import { Screen } from "@/components/screen";
import { errorInfo, isErrorCode } from "@/lib/errors";
import { leaveRoom } from "@/lib/room";
import { colors, space, text } from "@/theme";

// One screen for every failure. Open it with:
//   router.replace({ pathname: "/error", params: { code: "room_full" } })
export default function ErrorScreen() {
  const { code } = useLocalSearchParams<{ code?: string }>();
  const info = errorInfo[isErrorCode(code) ? code : "no_connection"];

  function goHome() {
    leaveRoom();
    router.replace("/");
  }

  return (
    <Screen>
      <Brand />
      <View style={styles.badge}>
        <Text style={styles.icon}>{info.icon}</Text>
      </View>
      <Text style={styles.title}>{info.title}</Text>
      <Text style={styles.message}>{info.message}</Text>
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
  actions: { marginTop: space.lg },
});
