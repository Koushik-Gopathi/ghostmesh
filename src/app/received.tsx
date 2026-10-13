import { Redirect } from "expo-router";
import * as Sharing from "expo-sharing";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { SecondaryButton } from "@/components/buttons";
import { EmptyState } from "@/components/empty-state";
import { FileRow } from "@/components/file-row";
import { Screen } from "@/components/screen";
import { goBack } from "@/lib/navigation";
import { iconFor } from "@/lib/outbox";
import { useSession } from "@/lib/session";
import { useReceivedFiles, type ReceivedFile } from "@/lib/transfer";
import { colors, space, text } from "@/theme";

// Opens the phone's share sheet, where the user can open the file in another
// app or save it somewhere permanent.
async function openFile(file: ReceivedFile) {
  try {
    await Sharing.shareAsync(file.uri, { mimeType: file.mimeType ?? undefined, dialogTitle: file.name });
  } catch {
    // The user closed the sheet, or no app can open this file.
  }
}

function percentOf(file: ReceivedFile) {
  if (file.bytes === 0) return 100;
  return Math.min(99, Math.floor((file.receivedBytes / file.bytes) * 100));
}

export default function ReceivedScreen() {
  const session = useSession();
  const files = useReceivedFiles();

  if (!session) return <Redirect href="/" />;

  return (
    <Screen center={false} scroll>
      <Brand spaced={false} />
      <Text style={styles.title}>Received</Text>

      {files.length === 0 ? (
        <EmptyState
          title="Nothing received yet"
          message="Files your laptop sends will appear here while the room is open."
        />
      ) : (
        <View style={styles.list}>
          {files.map((file) => (
            <FileRow
              key={file.id}
              name={file.name}
              bytes={file.bytes}
              icon={iconFor(file)}
              action={
                file.complete ? (
                  <Pressable
                    accessibilityLabel={`Open ${file.name}`}
                    accessibilityRole="button"
                    hitSlop={10}
                    onPress={() => openFile(file)}
                    style={({ pressed }) => pressed && styles.pressed}>
                    <Text style={styles.open}>Open</Text>
                  </Pressable>
                ) : (
                  <Text style={styles.percent}>{percentOf(file)}%</Text>
                )
              }
            />
          ))}
        </View>
      )}

      <Text style={styles.note}>
        GhostMesh doesn't keep these files. Open one and save it if you want to keep it. They are
        deleted when you close the room.
      </Text>
      <View style={styles.actions}>
        <SecondaryButton label="Back" onPress={() => goBack("/transfer")} />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  title: { ...text.title, marginTop: space.md },
  list: { gap: space.sm, marginTop: space.lg },
  open: { color: colors.brand, fontSize: 15, fontWeight: "600" },
  percent: { ...text.label, fontVariant: ["tabular-nums"] },
  pressed: { opacity: 0.5 },
  note: { ...text.small, maxWidth: 320, marginTop: space.lg },
  actions: { alignItems: "center", marginTop: space.md },
});
