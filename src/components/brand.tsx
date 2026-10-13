import { StyleSheet, Text } from "react-native";

import { colors, space } from "@/theme";

// The blue "GhostMesh" word at the top of every screen.
export function Brand({ spaced = true }: { spaced?: boolean }) {
  return <Text style={[styles.brand, spaced && styles.spaced]}>GhostMesh</Text>;
}

const styles = StyleSheet.create({
  brand: { color: colors.brand, fontSize: 18, fontWeight: "700", letterSpacing: 1 },
  spaced: { marginBottom: space.xl },
});
