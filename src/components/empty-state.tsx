import { StyleSheet, Text, View } from "react-native";

import { space, text } from "@/theme";

type Props = { icon?: string; title: string; message: string };

export function EmptyState({ icon = "📭", title, message }: Props) {
  return (
    <View style={styles.wrap}>
      <Text style={styles.icon}>{icon}</Text>
      <Text style={styles.title}>{title}</Text>
      <Text style={styles.message}>{message}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  wrap: { alignItems: "center", paddingVertical: space.xl },
  icon: { fontSize: 40 },
  title: { ...text.value, marginTop: space.md },
  message: { ...text.small, maxWidth: 260, marginTop: space.xs, textAlign: "center" },
});
