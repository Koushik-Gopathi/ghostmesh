import { ReactNode } from "react";
import { ScrollView, StyleSheet, View, ViewStyle } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import { colors, space } from "@/theme";

type Props = {
  children: ReactNode;
  /** Centre everything vertically. Use false for lists. */
  center?: boolean;
  /** Allow scrolling when the content is taller than the screen. */
  scroll?: boolean;
  style?: ViewStyle;
};

// The page every screen sits on: background colour, padding and safe area.
export function Screen({ children, center = true, scroll = false, style }: Props) {
  const content = [styles.content, center && styles.centered, style];

  return (
    <SafeAreaView style={styles.safeArea}>
      {scroll ? (
        <ScrollView contentContainerStyle={content} showsVerticalScrollIndicator={false}>
          {children}
        </ScrollView>
      ) : (
        <View style={content}>{children}</View>
      )}
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safeArea: { flex: 1, backgroundColor: colors.bg },
  content: { flexGrow: 1, padding: space.xl - 4 },
  centered: { alignItems: "center", justifyContent: "center" },
});
