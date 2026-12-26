// Tests for the picking seam: what the phone's file picker hands to the outbox.
// The picker and the file system are fakes shaped like their type definitions.

const mockPicker = { result: { canceled: true, assets: null } as unknown, lastOptions: null as unknown };
const mockDisk = new Map<string, number>(); // uri -> size of files the app can read

jest.mock("expo-document-picker", () => ({
  getDocumentAsync: async (options: unknown) => {
    mockPicker.lastOptions = options;
    return mockPicker.result;
  },
}));

jest.mock("expo-file-system", () => ({
  File: class {
    uri: string;
    constructor(uri: string) {
      this.uri = uri;
    }
    get exists() {
      return mockDisk.has(this.uri);
    }
    get size() {
      return mockDisk.get(this.uri) ?? 0;
    }
  },
}));

import { pickFiles } from "./picker";

const asset = (uri: string, name: string, size?: number, mimeType = "video/mp4") => ({ uri, name, size, mimeType });

beforeEach(() => {
  mockDisk.clear();
  mockPicker.lastOptions = null;
});

describe("pickFiles", () => {
  it("asks for many files and does not copy them first", async () => {
    mockPicker.result = { canceled: true, assets: null };

    await pickFiles();

    expect(mockPicker.lastOptions).toMatchObject({ multiple: true, copyToCacheDirectory: false });
  });

  it("returns nothing when the user cancels", async () => {
    mockPicker.result = { canceled: true, assets: null };

    expect(await pickFiles()).toEqual({ files: [], unreadable: [] });
  });

  it("returns the picked files with their size and type", async () => {
    mockDisk.set("content://media/1", 524_288_000);
    mockPicker.result = { canceled: false, assets: [asset("content://media/1", "trip.mp4", 524_288_000)] };

    expect(await pickFiles()).toEqual({
      files: [{ uri: "content://media/1", name: "trip.mp4", bytes: 524_288_000, mimeType: "video/mp4" }],
      unreadable: [],
    });
  });

  it("reads the size from the file when the picker gives none", async () => {
    mockDisk.set("content://photos/7", 20_480);
    mockPicker.result = { canceled: false, assets: [asset("content://photos/7", "clip.mp4")] };

    const { files } = await pickFiles();

    expect(files[0].bytes).toBe(20_480);
  });

  it("keeps a file the picker gave a size for, even if it can't be checked up front", async () => {
    // Some phones don't report picker links as existing until they are opened.
    mockPicker.result = { canceled: false, assets: [asset("content://media/5", "trip.mp4", 2048)] };

    const { files, unreadable } = await pickFiles();

    expect(files.map((file) => file.bytes)).toEqual([2048]);
    expect(unreadable).toEqual([]);
  });

  it("names files the phone can't read, such as cloud-only photos, instead of adding them", async () => {
    mockDisk.set("content://media/1", 100);
    mockPicker.result = {
      canceled: false,
      assets: [asset("content://media/1", "local.jpg", 100, "image/jpeg"), asset("content://cloud/9", "cloud.mp4")],
    };

    const { files, unreadable } = await pickFiles();

    expect(files.map((file) => file.name)).toEqual(["local.jpg"]);
    expect(unreadable).toEqual(["cloud.mp4"]);
  });
});
