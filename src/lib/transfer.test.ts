// Tests for the file transfer seam: files go out and come in through the data
// mockChannel. The mockChannel and the phone's file system are replaced by small
// in-memory fakes that follow the shapes in their type definitions.

type Sent = string | Uint8Array;

const mockFiles = new Map<string, Uint8Array>();

const mockChannel = {
  readyState: "open",
  bufferedAmount: 0,
  sent: [] as Sent[],
  onSend: null as null | ((data: Sent) => void),
  send(data: string | ArrayBufferView) {
    const copy = typeof data === "string" ? data : new Uint8Array((data as Uint8Array).slice());
    this.sent.push(copy);
    this.onSend?.(copy);
  },
};
let mockIncoming: ((data: string | ArrayBuffer) => void) | null = null;

jest.mock("./peer", () => ({
  getChannel: () => (mockChannel.readyState === "open" ? mockChannel : null),
  onChannelMessage: (handler: (data: string | ArrayBuffer) => void) => {
    mockIncoming = handler;
    return () => {
      mockIncoming = null;
    };
  },
}));

jest.mock("expo-file-system", () => {
  const join = (parent: unknown, name?: string) =>
    name === undefined ? String(parent) : `${(parent as { uri: string }).uri}/${name}`;

  class Directory {
    uri: string;
    constructor(parent: unknown, name?: string) {
      this.uri = join(parent, name);
    }
    get exists() {
      return true;
    }
    create() {}
    delete() {
      for (const key of [...mockFiles.keys()]) if (key.startsWith(this.uri)) mockFiles.delete(key);
    }
  }

  class File {
    uri: string;
    constructor(parent: unknown, name?: string) {
      this.uri = join(parent, name);
    }
    get size() {
      return mockFiles.get(this.uri)?.length ?? 0;
    }
    create() {
      mockFiles.set(this.uri, new Uint8Array(0));
    }
    open() {
      const uri = this.uri;
      let offset = 0;
      return {
        get size() {
          return mockFiles.get(uri)?.length ?? null;
        },
        readBytes(length: number) {
          const data = mockFiles.get(uri) ?? new Uint8Array(0);
          const chunk = data.slice(offset, offset + length);
          offset += chunk.length;
          return chunk;
        },
        writeBytes(bytes: Uint8Array) {
          const old = mockFiles.get(uri) ?? new Uint8Array(0);
          const next = new Uint8Array(old.length + bytes.length);
          next.set(old);
          next.set(bytes, old.length);
          mockFiles.set(uri, next);
        },
        close() {},
      };
    }
  }

  return { Directory, File, FileMode: { ReadOnly: "r", WriteOnly: "w" }, Paths: { cache: new Directory("cache") } };
});

import type { OutgoingFile } from "./outbox";
import {
  cancelSend,
  clearTransfers,
  getReceivedFiles,
  getSendState,
  resetSend,
  sendFiles,
  startReceiving,
} from "./transfer";

const KB = 1024;

function putFile(uri: string, length: number): Uint8Array {
  const data = new Uint8Array(length);
  for (let i = 0; i < length; i++) data[i] = i % 251;
  mockFiles.set(uri, data);
  return data;
}

function outgoing(uri: string, name: string, bytes: number): OutgoingFile {
  return { uri, name, bytes, mimeType: "image/jpeg" };
}

const textMessages = () =>
  mockChannel.sent.filter((m): m is string => typeof m === "string").map((m) => JSON.parse(m) as Record<string, unknown>);
const binaryMessages = () => mockChannel.sent.filter((m): m is Uint8Array => typeof m !== "string");

function joined(chunks: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(chunks.reduce((sum, chunk) => sum + chunk.length, 0));
  let offset = 0;
  for (const chunk of chunks) {
    out.set(chunk, offset);
    offset += chunk.length;
  }
  return out;
}

beforeEach(() => {
  clearTransfers();
  mockFiles.clear();
  mockChannel.readyState = "open";
  mockChannel.bufferedAmount = 0;
  mockChannel.sent = [];
  mockChannel.onSend = null;
});

describe("sending", () => {
  it("announces the file, sends it in 16 KB pieces, then marks the end", async () => {
    const data = putFile("photo.jpg", 40 * KB);

    await sendFiles([outgoing("photo.jpg", "photo.jpg", 40 * KB)]);

    const [meta, end] = textMessages();
    expect(meta).toMatchObject({ type: "file-meta", name: "photo.jpg", size: 40 * KB, mimeType: "image/jpeg" });
    expect(end).toEqual({ type: "file-end", id: meta.id });
    expect(binaryMessages().map((chunk) => chunk.length)).toEqual([16 * KB, 16 * KB, 8 * KB]);
    expect(joined(binaryMessages())).toEqual(data);
    expect(getSendState()).toMatchObject({ status: "done", sentBytes: 40 * KB, totalBytes: 40 * KB });
  });

  it("announces the size on disk when the picker reported none", async () => {
    putFile("video.mp4", 20 * KB);

    await sendFiles([outgoing("video.mp4", "video.mp4", 0)]);

    expect(textMessages()[0]).toMatchObject({ type: "file-meta", size: 20 * KB });
    expect(binaryMessages().reduce((sum, chunk) => sum + chunk.length, 0)).toBe(20 * KB);
  });

  it("sends an empty file as just a start and an end", async () => {
    putFile("empty.txt", 0);

    await sendFiles([outgoing("empty.txt", "empty.txt", 0)]);

    expect(textMessages().map((m) => m.type)).toEqual(["file-meta", "file-end"]);
    expect(binaryMessages()).toHaveLength(0);
    expect(getSendState().status).toBe("done");
  });

  it("sends several files one after another", async () => {
    putFile("a.jpg", 10 * KB);
    putFile("b.pdf", 20 * KB);

    await sendFiles([outgoing("a.jpg", "a.jpg", 10 * KB), outgoing("b.pdf", "b.pdf", 20 * KB)]);

    expect(textMessages().map((m) => `${m.type}:${m.name ?? ""}`)).toEqual([
      "file-meta:a.jpg",
      "file-end:",
      "file-meta:b.pdf",
      "file-end:",
    ]);
    expect(getSendState()).toMatchObject({ status: "done", sentBytes: 30 * KB });
  });

  it("fails without sending when there is no open connection", async () => {
    putFile("photo.jpg", 10 * KB);
    mockChannel.readyState = "closed";

    await sendFiles([outgoing("photo.jpg", "photo.jpg", 10 * KB)]);

    expect(mockChannel.sent).toHaveLength(0);
    expect(getSendState().status).toBe("failed");
  });

  it("fails when the connection drops halfway", async () => {
    putFile("video.mp4", 64 * KB);
    mockChannel.onSend = () => {
      if (binaryMessages().length === 2) mockChannel.readyState = "closed";
    };

    await sendFiles([outgoing("video.mp4", "video.mp4", 64 * KB)]);

    expect(getSendState().status).toBe("failed");
    expect(textMessages().map((m) => m.type)).not.toContain("file-end");
  });

  it("stops and tells the other side when cancelled", async () => {
    putFile("video.mp4", 64 * KB);
    mockChannel.onSend = () => {
      if (binaryMessages().length === 1) cancelSend();
    };

    await sendFiles([outgoing("video.mp4", "video.mp4", 64 * KB)]);

    const types = textMessages().map((m) => m.type);
    expect(types).toContain("file-cancel");
    expect(types).not.toContain("file-end");
    expect(getSendState().status).toBe("cancelled");
  });

  it("can start again after finishing", async () => {
    putFile("a.jpg", KB);
    await sendFiles([outgoing("a.jpg", "a.jpg", KB)]);
    resetSend();

    expect(getSendState().status).toBe("idle");
  });
});

describe("receiving", () => {
  const text = (value: object) => mockIncoming!(JSON.stringify(value));
  const bytes = (data: Uint8Array) => mockIncoming!(data.slice().buffer);

  beforeEach(() => startReceiving());

  it("rebuilds a file from its pieces", () => {
    const data = putFile("source", 40 * KB);

    text({ type: "file-meta", id: "1", name: "notes.pdf", size: 40 * KB, mimeType: "application/pdf" });
    bytes(data.slice(0, 16 * KB));
    bytes(data.slice(16 * KB, 32 * KB));
    bytes(data.slice(32 * KB));
    text({ type: "file-end", id: "1" });

    const [file] = getReceivedFiles();
    expect(file).toMatchObject({ name: "notes.pdf", bytes: 40 * KB, receivedBytes: 40 * KB, complete: true });
    expect(mockFiles.get(file.uri)).toEqual(data);
  });

  it("shows progress while pieces arrive", () => {
    text({ type: "file-meta", id: "1", name: "big.mp4", size: 40 * KB });
    bytes(new Uint8Array(16 * KB));

    expect(getReceivedFiles()[0]).toMatchObject({ receivedBytes: 16 * KB, complete: false });
  });

  it("finishes a file when all its bytes arrive, even without an end message", () => {
    text({ type: "file-meta", id: "1", name: "photo.jpg", size: 20 * KB });
    bytes(new Uint8Array(16 * KB));
    bytes(new Uint8Array(4 * KB));

    expect(getReceivedFiles()[0].complete).toBe(true);
  });

  it("finishes an empty file straight away", () => {
    text({ type: "file-meta", id: "1", name: "empty.txt", size: 0 });

    expect(getReceivedFiles()[0]).toMatchObject({ bytes: 0, complete: true });
  });

  it("keeps a file name from the network inside its own folder", () => {
    text({ type: "file-meta", id: "1", name: "../../etc/passwd", size: 4 });
    bytes(new Uint8Array(4));

    const [file] = getReceivedFiles();
    expect(file.name).toBe("../../etc/passwd");
    // Stored directly in the received folder: the name has no path separators left.
    expect(file.uri.startsWith("cache/ghostmesh-received/")).toBe(true);
    expect(file.uri.slice("cache/ghostmesh-received/".length)).not.toMatch(/[\\/]/);
  });

  it("forgets everything received when the room closes", () => {
    text({ type: "file-meta", id: "1", name: "photo.jpg", size: 4 });
    bytes(new Uint8Array(4));

    clearTransfers();

    expect(getReceivedFiles()).toEqual([]);
    expect([...mockFiles.keys()].some((key) => key.startsWith("cache/ghostmesh-received"))).toBe(false);
  });
});
