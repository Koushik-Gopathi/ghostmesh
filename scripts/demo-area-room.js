// Opens a room that only opens inside an area, to try the phone's location
// proof before the website can send areas.
//
//   node scripts/demo-area-room.js <lat> <lon> [radiusMeters] [serverUrl]
//   node scripts/demo-area-room.js 17.3850 78.4867 300
//
// Prints the QR text to scan (make it into a QR at any QR site, or show the
// printed link). Keeps the room open for 10 minutes, and prints what happens.
// Uses the Render server unless you pass another address.
const [lat, lon] = [Number(process.argv[2]), Number(process.argv[3])];
const radius = Number(process.argv[4] ?? 300);
const url = process.argv[5] ?? "wss://ghostmesh-server.onrender.com/ws";
if (!Number.isFinite(lat) || !Number.isFinite(lon)) {
  console.error("usage: node scripts/demo-area-room.js <lat> <lon> [radiusMeters] [serverUrl]");
  process.exit(1);
}

// A square around the point. 1 degree of latitude is about 111 km.
const dLat = radius / 111_000;
const dLon = radius / (111_000 * Math.cos((lat * Math.PI) / 180));
const micro = (degrees) => Math.round(degrees * 1_000_000);
const area = { minLat: micro(lat - dLat), maxLat: micro(lat + dLat), minLon: micro(lon - dLon), maxLon: micro(lon + dLon) };

const roomId = `demo-${Math.random().toString(36).slice(2, 10)}`;
const ws = new WebSocket(url);
const log = (text) => console.log(`${new Date().toLocaleTimeString()}  ${text}`);

ws.onopen = () => ws.send(JSON.stringify({ type: "create_room", roomId, senderId: "demo-laptop", payload: { area } }));
ws.onmessage = (event) => {
  const message = JSON.parse(event.data);
  if (message.type === "room_created") {
    log(`room ${roomId} is open, area ${radius} m around ${lat}, ${lon}`);
    console.log(`\nQR text:\n  {"roomId":"${roomId}"}\n`);
  } else if (message.type === "peer_joined") {
    log("the phone proved it is inside the area and joined ✅");
  } else if (message.type === "error") {
    log(`server error: ${JSON.stringify(message.payload)}`);
  } else {
    log(`${message.type}`);
  }
};
ws.onerror = () => log(`could not reach ${url}`);
ws.onclose = () => process.exit(0);
setTimeout(() => ws.close(), 10 * 60 * 1000);
