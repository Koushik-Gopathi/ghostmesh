import * as DocumentPicker from "expo-document-picker";
import { File } from "expo-file-system";
import { Redirect, router } from "expo-router";
import { useState } from "react";
import { StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { PrimaryButton, SecondaryButton } from "@/components/buttons";
import { EmptyState } from "@/components/empty-state";
import { FileRow } from "@/components/file-row";
import { Screen } from "@/components/screen";
import { formatBytes } from "@/lib/format";
import { goBack } from "@/lib/navigation";
import { addToOutbox, iconFor, removeFromOutbox, useOutbox } from "@/lib/outbox";
import { useSession } from "@/lib/session";
import { resetSend } from "@/lib/transfer";
import { colors, space, text } from "@/theme";

export default function SendScreen() {
  const session = useSession();
  const files = useOutbox();
  const [picking, setPicking] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!session) return <Redirect href="/" />;

  const total = files.reduce((sum, file) => sum + file.bytes, 0);

  // Opens the phone's own Files app. The user can pick one file or many.
  async function pickFiles() {
    if (picking) return;
    setPicking(true);
    setError(null);
    try {
      const result = await DocumentPicker.getDocumentAsync({
        multiple: true,
        // Copy into the app's cache so the file can still be read when we send it.
        copyToCacheDirectory: true,
      });
      if (result.canceled) return;

      addToOutbox(
        result.assets.map((asset) => ({
          uri: asset.uri,
          name: asset.name,
          // Some sources (Google Photos, cloud files) report no size. The file has
          // been copied to the cache by now, so read its real size from disk.
          bytes: asset.size || new File(asset.uri).size,
          mimeType: asset.mimeType ?? null,
        })),
      );
    } catch {
      setError("Couldn't open your files. Please try again.");
    } finally {
      setPicking(false);
    }
  }

  return (
    <Screen center={false} scroll>
      <Brand spaced={false} />
      <Text style={styles.title}>Send to laptop</Text>

      {files.length === 0 ? (
        <EmptyState icon="📂" title="No files yet" message="Choose files from your phone to send to your laptop." />
      ) : (
        <View style={styles.list}>
          {files.map((file) => (
            <FileRow
              key={file.uri}
              name={file.name}
              bytes={file.bytes}
              icon={iconFor(file)}
              onRemove={() => removeFromOutbox(file.uri)}
            />
          ))}
          <Text style={styles.total}>
            {files.length} {files.length === 1 ? "file" : "files"} · {formatBytes(total)}
          </Text>
        </View>
      )}

      {error ? <Text style={styles.error}>{error}</Text> : null}

      <View style={styles.actions}>
        <SecondaryButton
          label={picking ? "Opening files…" : files.length === 0 ? "Choose files" : "+ Add more"}
          onPress={pickFiles}
        />
        <PrimaryButton label="Send" disabled={files.length === 0} onPress={() => {
            resetSend(); // start the next transfer from a clean state
            router.push("/progress");
          }} />
        <SecondaryButton label="Back" onPress={() => goBack("/transfer")} />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  title: { ...text.title, marginTop: space.md },
  list: { gap: space.sm, marginTop: space.lg },
  total: { ...text.label, marginTop: space.xs },
  error: { ...text.small, color: colors.danger, marginTop: space.md, textAlign: "center" },
  actions: { alignItems: "center", gap: space.sm, marginTop: space.xl },
});
