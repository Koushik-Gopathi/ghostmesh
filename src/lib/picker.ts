import * as DocumentPicker from "expo-document-picker";
import { File } from "expo-file-system";

import type { OutgoingFile } from "./outbox";

export type PickResult = {
  files: OutgoingFile[];
  /** Names of picked files the phone can't read (for example cloud-only photos). */
  unreadable: string[];
};

// Opens the phone's own file picker.
//
// Files are NOT copied into the app first: copying a big video takes many
// seconds while GhostMesh sits in the background behind the picker, and the
// phone may freeze the app and drop the connection meanwhile. The picked file
// is read straight from where it is when it is sent.
export async function pickFiles(): Promise<PickResult> {
  const result = await DocumentPicker.getDocumentAsync({ multiple: true, copyToCacheDirectory: false });
  if (result.canceled || !result.assets) return { files: [], unreadable: [] };

  const files: OutgoingFile[] = [];
  const unreadable: string[] = [];
  for (const asset of result.assets) {
    // Some sources (Google Photos, cloud files) report no size: read it from
    // the file. Only when neither the picker nor the file gives one is the
    // file treated as unreadable. (A picker link may not show as existing
    // until it is opened, so a size from the picker is trusted as it is.)
    let bytes = asset.size ?? 0;
    if (!bytes) {
      const file = new File(asset.uri);
      if (!file.exists) {
        unreadable.push(asset.name);
        continue;
      }
      bytes = file.size;
    }
    files.push({ uri: asset.uri, name: asset.name, bytes, mimeType: asset.mimeType ?? null });
  }
  return { files, unreadable };
}
