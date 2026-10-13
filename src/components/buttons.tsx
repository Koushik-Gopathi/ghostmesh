import { Pressable, StyleSheet, Text } from "react-native";

import { colors, radius, space } from "@/theme";

type PrimaryProps = {
  label: string;
  onPress: () => void;
  disabled?: boolean;
  tone?: "dark" | "danger";
};

export function PrimaryButton({ label, onPress, disabled = false, tone = "dark" }: PrimaryProps) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled }}
      disabled={disabled}
      onPress={onPress}
      style={({ pressed }) => [
        styles.primary,
        tone === "danger" && styles.danger,
        disabled && styles.disabled,
        pressed && !disabled && styles.pressed,
      ]}>
      <Text style={[styles.primaryLabel, disabled && styles.disabledLabel]}>{label}</Text>
    </Pressable>
  );
}

export function SecondaryButton({ label, onPress }: { label: string; onPress: () => void }) {
  return (
    <Pressable
      accessibilityRole="button"
      onPress={onPress}
      style={({ pressed }) => [styles.secondary, pressed && styles.pressed]}>
      <Text style={styles.secondaryLabel}>{label}</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  primary: {
    minWidth: 180,
    alignItems: "center",
    paddingVertical: 14,
    paddingHorizontal: space.lg,
    borderRadius: radius.sm,
    backgroundColor: colors.dark,
  },
  danger: { backgroundColor: colors.danger },
  disabled: { backgroundColor: colors.disabled },
  pressed: { opacity: 0.75 },
  primaryLabel: { color: "#ffffff", fontSize: 16, fontWeight: "600" },
  disabledLabel: { color: "#f8fafc" },
  secondary: { paddingVertical: 12, paddingHorizontal: space.lg },
  secondaryLabel: { color: colors.brand, fontSize: 16, fontWeight: "600" },
});
