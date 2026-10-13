import { ReactNode } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { formatBytes } from "@/lib/format";
import { colors, radius, space, text } from "@/theme";

type Props = {
  name: string;
  bytes: number;
  icon?: string;
  /** Shown on the right: a button, a status, anything. */
  action?: ReactNode;
  onRemove?: () => void;
};

export function FileRow({ name, bytes, icon = "📄", action, onRemove }: Props) {
  return (
    <View style={styles.row}>
      <Text style={styles.icon}>{icon}</Text>
      <View style={styles.details}>
        <Text numberOfLines={1} style={styles.name}>
          {name}
        </Text>
        <Text style={text.label}>{formatBytes(bytes)}</Text>
      </View>
      {action}
      {onRemove ? (
        <Pressable
          accessibilityLabel={`Remove ${name}`}
          accessibilityRole="button"
          hitSlop={10}
          onPress={onRemove}
          style={({ pressed }) => pressed && styles.pressed}>
          <Text style={styles.remove}>✕</Text>
        </Pressable>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  row: {
    flexDirection: "row",
    alignItems: "center",
    gap: space.sm,
    paddingVertical: space.sm,
    paddingHorizontal: space.md - 4,
    borderRadius: radius.sm,
    backgroundColor: colors.surface,
  },
  icon: { fontSize: 22 },
  details: { flex: 1, minWidth: 0 },
  name: { ...text.value, fontSize: 15 },
  remove: { color: colors.muted, fontSize: 18, paddingHorizontal: space.xs },
  pressed: { opacity: 0.5 },
});
