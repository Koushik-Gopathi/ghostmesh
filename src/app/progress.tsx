import { useKeepAwake } from "expo-keep-awake";
import { Redirect, router } from "expo-router";
import { useEffect } from "react";
import { StyleSheet, Text, View } from "react-native";

import { Brand } from "@/components/brand";
import { PrimaryButton, SecondaryButton } from "@/components/buttons";
import { ProgressBar } from "@/components/progress-bar";
import { Screen } from "@/components/screen";
import { formatBytes, formatSecondsLeft, transferRate } from "@/lib/format";
import { goBack } from "@/lib/navigation";
import { clearOutbox, useOutbox } from "@/lib/outbox";
import { useSession } from "@/lib/session";
import { cancelSend, resetSend, sendFiles, useSendState } from "@/lib/transfer";
import { colors, radius, space, text } from "@/theme";

const TITLES = {
  idle: "Getting ready",
  sending: "Sending",
  done: "Sent",
  failed: "Couldn't send",
  cancelled: "Cancelled",
} as const;

export default function ProgressScreen() {
  useKeepAwake(); // the screen stays on while files send
  const session = useSession();
  const files = useOutbox();
  const send = useSendState();
  const hasFiles = files.length > 0;

  // REAL: read each picked file in 16 KB pieces and push them over the
  // direct WebRTC channel. The numbers below are actual bytes sent.
  useEffect(() => {
    if (session && hasFiles && send.status === "idle") sendFiles(files);
  }, [session, hasFiles, files, send.status]);

  if (!session) return <Redirect href="/" />;
  // Nothing picked (e.g. opened from the dev menu). "done" is allowed through
  // because finishing clears the list just before we leave this screen.
  if (!hasFiles && send.status !== "done") return <Redirect href="/send" />;

  const total = send.totalBytes || files.reduce((sum, file) => sum + file.bytes, 0);
  const percent = total === 0 ? 0 : Math.floor((send.sentBytes / total) * 100);
  const rate =
    send.status === "sending" && send.startedAt
      ? transferRate(send.sentBytes, total, Date.now() - send.startedAt)
      : null;
  const speed = rate && rate.bytesPerSecond > 0 ? `${formatBytes(rate.bytesPerSecond)}/s` : "";
  const timeLeft = rate ? formatSecondsLeft(rate.secondsLeft) : "";
  const title =
    send.status === "sending" && send.currentName ? `Sending ${send.currentName}` : TITLES[send.status];

  function finish() {
    clearOutbox();
    router.replace("/transfer");
  }

  function retry() {
    resetSend(); // back to "idle", and the effect above starts the send again
  }

  function leave() {
    goBack("/send");
  }

  return (
    <Screen>
      <Brand />
      <Text numberOfLines={2} style={styles.title}>
        {title}
      </Text>

      <View style={styles.barWrap}>
        <ProgressBar percent={send.status === "done" ? 100 : percent} />
        <Text style={styles.percent}>{send.status === "done" ? 100 : percent}%</Text>
      </View>

      <Text style={styles.detail}>
        {formatBytes(send.sentBytes)} of {formatBytes(total)}
        {files.length > 1 ? ` · ${files.length} files` : ""}
      </Text>
      {speed ? (
        <Text style={styles.detail}>
          {speed}
          {timeLeft ? ` · ${timeLeft}` : ""}
        </Text>
      ) : null}

      {send.status === "sending" ? (
        <View style={styles.note}>
          <Text style={styles.noteText}>Keep GhostMesh open until the transfer finishes.</Text>
        </View>
      ) : null}

      {send.status === "failed" ? (
        <View style={[styles.note, styles.noteError]}>
          <Text style={[styles.noteText, styles.noteErrorText]}>
            The direct link to your laptop is not open, or it dropped. Nothing more was sent.
          </Text>
        </View>
      ) : null}

      <View style={styles.actions}>
        {send.status === "sending" ? <SecondaryButton label="Cancel" onPress={cancelSend} /> : null}
        {send.status === "done" ? <PrimaryButton label="Done" onPress={finish} /> : null}
        {send.status === "failed" || send.status === "cancelled" ? (
          <>
            <PrimaryButton label="Try again" onPress={retry} />
            <SecondaryButton label="Back" onPress={leave} />
          </>
        ) : null}
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  title: { ...text.title, maxWidth: 320, textAlign: "center" },
  barWrap: { alignSelf: "stretch", maxWidth: 340, alignItems: "center", gap: space.sm, marginTop: space.xl },
  percent: { ...text.value, fontVariant: ["tabular-nums"] },
  detail: { ...text.small, marginTop: space.sm, textAlign: "center" },
  note: {
    maxWidth: 320,
    marginTop: space.lg,
    paddingHorizontal: space.md,
    paddingVertical: space.sm,
    borderRadius: radius.md,
    backgroundColor: colors.infoBg,
  },
  noteText: { color: colors.infoText, fontSize: 14, lineHeight: 20, textAlign: "center" },
  noteError: { backgroundColor: colors.dangerBg },
  noteErrorText: { color: colors.danger },
  actions: { alignItems: "center", gap: space.xs, marginTop: space.lg },
});
