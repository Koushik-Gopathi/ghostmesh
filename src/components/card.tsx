import { ReactNode } from "react";
import { StyleSheet, Text, View, ViewStyle } from "react-native";

import { colors, radius, space, text } from "@/theme";

// The white rounded box used for grouped information.
export function Card({ children, style }: { children: ReactNode; style?: ViewStyle }) {
  return <View style={[styles.card, style]}>{children}</View>;
}

type InfoRowProps = {
  label: string;
  value: string;
  tone?: "default" | "success";
  spaced?: boolean;
};

// A label above a value, e.g. "Connection" / "Encrypted and ready".
export function InfoRow({ label, value, tone = "default", spaced = false }: InfoRowProps) {
  return (
    <View style={spaced && styles.spaced}>
      <Text style={text.label}>{label}</Text>
      <Text style={[styles.value, tone === "success" && styles.success]}>{value}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  card: {
    alignSelf: "stretch",
    maxWidth: 340,
    padding: space.md + 2,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
  },
  spaced: { marginTop: space.md - 2 },
  value: { ...text.value, marginTop: space.xs },
  success: { color: colors.successText },
});
