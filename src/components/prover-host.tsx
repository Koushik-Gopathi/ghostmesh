import { Asset } from "expo-asset";
import { useEffect, useRef } from "react";
import { StyleSheet, View } from "react-native";
import { WebView, type WebViewMessageEvent } from "react-native-webview";

import { attachProverHost, detachProverHost, onProverMessage } from "@/lib/prover";
import { WASM_EXEC_JS } from "@/lib/wasm-exec.generated";

// A hidden web view that runs the WebAssembly location prover.
//
// React Native's own JavaScript engine can't run WebAssembly, but a web view
// can. The page below loads Go's WebAssembly loader, the prover and the
// proving key, then answers "prove" messages with a proof. The phone's
// position goes in, only the proof comes out, and nothing leaves the phone.

// Built by `npm run build:prover`.
const PROVER_WASM = require("../../assets/prover/prover.wasm");
const PROVING_KEY = require("../../assets/prover/geofence.pk");

const PAGE = `<!DOCTYPE html><html><head><meta charset="utf-8"></head><body>
<script>${WASM_EXEC_JS}</script>
<script>
function post(message) { window.ReactNativeWebView.postMessage(JSON.stringify(message)); }

// fetch() can't read file:// addresses inside an Android web view; XHR can.
function readBytes(uri) {
  return new Promise(function (resolve, reject) {
    var xhr = new XMLHttpRequest();
    xhr.open("GET", uri);
    xhr.responseType = "arraybuffer";
    xhr.onload = function () { xhr.response ? resolve(xhr.response) : reject(new Error("empty " + uri)); };
    xhr.onerror = function () { reject(new Error("could not read " + uri)); };
    xhr.send();
  });
}

async function start(message) {
  try {
    var go = new Go();
    var wasm = await readBytes(message.wasmUri);
    var result = await WebAssembly.instantiate(wasm, go.importObject);
    go.run(result.instance);
    var key = new Uint8Array(await readBytes(message.keyUri));
    var error = ghostmeshLoadKey(key);
    post(error ? { type: "failed", error: error } : { type: "ready" });
  } catch (e) {
    post({ type: "failed", error: String((e && e.message) || e) });
  }
}

function onMessage(event) {
  var message;
  try { message = JSON.parse(event.data); } catch (e) { return; }
  if (message.type === "start") {
    start(message);
  } else if (message.type === "prove") {
    var result;
    try { result = JSON.parse(ghostmeshProve(JSON.stringify(message.input))); }
    catch (e) { result = { error: String((e && e.message) || e) }; }
    post({ type: "result", id: message.id, result: result });
  }
}
window.addEventListener("message", onMessage);
document.addEventListener("message", onMessage);
</script></body></html>`;

async function localUri(module: number): Promise<string> {
  const asset = Asset.fromModule(module);
  await asset.downloadAsync();
  if (!asset.localUri) throw new Error("prover file is missing from the app");
  return asset.localUri;
}

export function ProverHost() {
  const view = useRef<WebView>(null);
  // A "start" sent before the page has loaded would be lost, so hold it.
  const loaded = useRef(false);
  const startWhenLoaded = useRef(false);

  const sendStart = () => {
    Promise.all([localUri(PROVER_WASM), localUri(PROVING_KEY)])
      .then(([wasmUri, keyUri]) => view.current?.postMessage(JSON.stringify({ type: "start", wasmUri, keyUri })))
      .catch((error: Error) => onProverMessage(JSON.stringify({ type: "failed", error: error.message })));
  };

  useEffect(() => {
    attachProverHost({
      post: (message) => view.current?.postMessage(message),
      start: () => {
        if (loaded.current) sendStart();
        else startWhenLoaded.current = true;
      },
    });
    return detachProverHost;
  }, []);

  return (
    <View pointerEvents="none" style={styles.hidden}>
      <WebView
        ref={view}
        source={{ html: PAGE, baseUrl: "file:///android_asset/" }}
        originWhitelist={["*"]}
        javaScriptEnabled
        // The page reads the prover files from the app's own storage.
        allowFileAccess
        allowFileAccessFromFileURLs
        allowUniversalAccessFromFileURLs
        onMessage={(event: WebViewMessageEvent) => onProverMessage(event.nativeEvent.data)}
        onLoadEnd={() => {
          loaded.current = true;
          if (startWhenLoaded.current) {
            startWhenLoaded.current = false;
            sendStart();
          }
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  hidden: { position: "absolute", width: 1, height: 1, opacity: 0, left: -10, top: -10 },
});
