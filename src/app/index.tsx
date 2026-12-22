import { router, useFocusEffect } from "expo-router";
import { useCallback } from "react";
import { StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { PrimaryButton } from "@/components/buttons";
import { Card } from "@/components/card";
import { Screen } from "@/components/screen";
import { leaveRoom } from "@/lib/room";
import { colors, space, text } from "@/theme";

// Temporary until spec 6 (location proof on the phone) lands; see docs/SPECS.md.
const STEPS = ["1. Scan the QR code", "2. Join the room", "3. Send files directly"];

export default function HomeScreen() {
  // Back on the home screen means no room is active, so close the socket and forget any old secret
  // (covers the Android back button, not only "Close room").
  useFocusEffect(
    useCallback(() => {
      leaveRoom();
    }, []),
  );

  return (
    <Screen>
      <Brand />
      <Text style={styles.title}>Private file transfer between your devices.</Text>
      <Text style={styles.subtitle}>No accounts. No cloud storage. No tracking.</Text>

      <Card style={styles.card}>
        <Text style={styles.cardTitle}>How it works:</Text>
        {STEPS.map((step) => (
          <Text key={step} style={styles.step}>
            {step}
          </Text>
        ))}
      </Card>

      <View style={styles.actions}>
        <PrimaryButton label="Scan QR" onPress={() => router.push("/scanner")} />
      </View>

    </Screen>
  );
}

const styles = StyleSheet.create({
  title: { maxWidth: 340, fontSize: 28, fontWeight: "bold", lineHeight: 36, textAlign: "center", color: colors.text },
  subtitle: { ...text.subtitle, marginTop: space.sm, textAlign: "center", color: colors.muted },
  card: { marginTop: space.xl + 4 },
  cardTitle: { ...text.value, marginBottom: space.sm },
  step: { marginTop: space.xs, fontSize: 16, color: "#334155" },
  actions: { marginTop: space.lg },
});
