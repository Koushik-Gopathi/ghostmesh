import React, { useState, useEffect, useRef } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { Brand } from './brand';
import { Button } from './buttons';
import { Card } from './card';
import { EmptyState } from './empty-state';
import { FileRow } from './file-row';
import { ProgressBar } from './progress-bar';
import { ZkBadge } from './zk-badge';

const WS_URL = "ws://localhost:8080/ws";

export const Screen = () => {
  // Navigation & Dev Inspector
  const [devMode, setDevMode] = useState(false);

  // Connection & Room States
  const [wsConnected, setWsConnected] = useState(false);
  const [roomToken, setRoomToken] = useState("");
  const [peerConnected, setPeerConnected] = useState(false);
  const [p2pStatus, setP2pStatus] = useState("disconnected"); // disconnected | connecting | connected
  const [zkVerified, setZkVerified] = useState(false);
  const [joinInputRoom, setJoinInputRoom] = useState("");
  
  // File & Payload Streaming States
  const [transferProgress, setTransferProgress] = useState(0);
  const [files, setFiles] = useState([]);
  const [logs, setLogs] = useState([]);
  const [chatMessage, setChatMessage] = useState("");

  // Refs for WebSockets and WebRTC
  const wsRef = useRef(null);
  const pcRef = useRef(null);
  const dcRef = useRef(null);
  const clientId = useRef("peer_" + Math.random().toString(36).substring(2, 7));

  const addLog = (msg) => {
    const time = new Date().toLocaleTimeString();
    setLogs((prev) => [...prev.slice(-15), `[${time}] ${msg}`]);
  };

  // 1. Initialize WebSocket Connection to Go Backend
  useEffect(() => {
    const ws = new WebSocket(WS_URL);
    wsRef.current = ws;

    ws.onopen = () => {
      setWsConnected(true);
      addLog("Connected to Go WebSocket Signaling Server (:8080/ws)");
    };

    ws.onmessage = async (event) => {
      try {
        const msg = JSON.parse(event.data);
        addLog(`Inbound [${msg.type}] from ${msg.senderId}`);

        switch (msg.type) {
          case "room_created":
            addLog(`Room ${msg.roomId} allocated in volatile RAM. Ready for peer.`);
            break;

          case "peer_joined":
            addLog("Peer passed geofence and joined room! Starting WebRTC Offer...");
            setPeerConnected(true);
            setZkVerified(true);
            createOffer(msg.roomId);
            break;

          case "offer":
            addLog("Received WebRTC Offer. Generating SDP Answer...");
            handleOffer(msg.payload, msg.roomId);
            break;

          case "answer":
          addLog("Received Answer from mobile. Finalizing P2P tunnel...");
          if (pcRef.current) {
            // Check if we are actually waiting for an answer
            if (pcRef.current.signalingState === "have-local-offer") {
              await pcRef.current.setRemoteDescription(new RTCSessionDescription(msg.payload));
              addLog("Remote description applied successfully.");
            } else {
              console.warn("Ignored redundant answer. Current signaling state:", pcRef.current.signalingState);
            }
          }
          break;

          case "ice_candidate":
            if (pcRef.current && msg.payload) {
              await pcRef.current.addIceCandidate(new RTCIceCandidate(msg.payload));
            }
            break;

          case "error":
            addLog(`[SERVER ERROR] ${msg.payload?.message || "Unknown error"}`);
            setP2pStatus("disconnected");
            break;

          default:
            break;
        }
      } catch (err) {
        addLog(`Failed to parse WebSocket message: ${err}`);
      }
    };

    ws.onclose = () => {
      setWsConnected(false);
      setP2pStatus("disconnected");
      addLog("WebSocket disconnected. Check if Go backend is running.");
    };

    return () => {
      ws.close();
    };
  }, []);

  // 2. WebRTC Setup Helper
  const setupPeerConnection = (targetRoomId) => {
    const pc = new RTCPeerConnection({
      iceServers: [{ urls: "stun:stun.l.google.com:19302" }]
    });

    pc.onicecandidate = (event) => {
      if (event.candidate && wsRef.current) {
        wsRef.current.send(JSON.stringify({
          type: "ice_candidate",
          roomId: targetRoomId,
          senderId: clientId.current,
          payload: event.candidate
        }));
      }
    };

    pc.ondatachannel = (event) => {
      addLog("Inbound RTCDataChannel detected!");
      dcRef.current = event.channel;
      bindDataChannelEvents(event.channel);
    };

    pcRef.current = pc;
    return pc;
  };

  // Add this helper buffer state at the top of Screen component:
const receivedChunksRef = useRef([]);

const bindDataChannelEvents = (channel) => {
  // Ensure the channel accepts binary chunks
  channel.binaryType = "arraybuffer";

  channel.onopen = () => {
    addLog("P2P DataChannel OPEN! Ready for file streaming.");
    setP2pStatus("connected");
  };

  channel.onmessage = (event) => {
    // 1. If receiving raw binary chunk
    if (event.data instanceof ArrayBuffer) {
      receivedChunksRef.current.push(event.data);
      addLog(`Received binary chunk: ${event.data.byteLength} bytes`);
      return;
    }

    // 2. If receiving control/metadata messages (JSON)
    try {
      const parsed = JSON.parse(event.data);
      
      // Mobile notifies file transfer completed
      if (parsed.type === "FILE_END") {
        const fileBlob = new Blob(receivedChunksRef.current, { type: parsed.mimeType || "application/octet-stream" });
        const downloadUrl = URL.createObjectURL(fileBlob);

        // Add file to the list so FileRow displays it!
        setFiles((prev) => [
          ...prev,
          {
            name: parsed.fileName || `received_file_${Date.now()}`,
            size: `${(fileBlob.size / 1024).toFixed(1)} KB`,
            status: "completed",
            url: downloadUrl, // download link
          },
        ]);

        addLog(`File "${parsed.fileName}" assembled successfully in RAM!`);
        receivedChunksRef.current = []; // Wipe chunk buffer from RAM
        return;
      }
    } catch (e) {
      // Plain text payload fallback
      addLog(`P2P INBOUND: ${event.data}`);
      setFiles((prev) => [
        ...prev,
        {
          name: `message_${Date.now()}.txt`,
          size: `${event.data.length} B`,
          status: "completed",
        },
      ]);
    }
  };

  channel.onclose = () => {
    addLog("P2P DataChannel closed.");
    setP2pStatus("disconnected");
  };
};

  // 3. Desktop Host: Create Room & WebRTC Offer
  const handleCreateRoom = () => {
    const newRoom = "GM-" + Math.floor(1000 + Math.random() * 9000);
    setRoomToken(newRoom);
    setupPeerConnection(newRoom);

    // Host establishes data channel
    const dc = pcRef.current.createDataChannel("ghostmesh-relay");
    dcRef.current = dc;
    bindDataChannelEvents(dc);

    // Send contract frozen JSON
    wsRef.current.send(JSON.stringify({
      type: "create_room",
      roomId: newRoom,
      senderId: clientId.current,
      payload: {}
    }));
  };

  const createOffer = async (targetRoomId) => {
    setP2pStatus("connecting");
    const offer = await pcRef.current.createOffer();
    await pcRef.current.setLocalDescription(offer);

    wsRef.current.send(JSON.stringify({
      type: "offer",
      roomId: targetRoomId,
      senderId: clientId.current,
      payload: offer
    }));
  };

  // 4. Mobile Peer: Join Room with Simulated ZK Geofence Proof
  const handleJoinRoom = () => {
    if (!joinInputRoom) return;
    const targetRoom = joinInputRoom.trim();
    setRoomToken(targetRoom);
    setupPeerConnection(targetRoom);

    // Simulated Groth16 Proof (PublicSignal 1 = Passed Geofence)
    const mockZkProof = {
      proof: {
        pi_a: ["0x12", "0x34"],
        pi_b: [["0x56", "0x78"]],
        pi_c: ["0x9a", "0xbc"]
      },
      publicSignals: ["1"]
    };

    addLog(`Computing on-device ZK proof for ${targetRoom}...`);
    wsRef.current.send(JSON.stringify({
      type: "join_room",
      roomId: targetRoom,
      senderId: clientId.current,
      payload: mockZkProof
    }));
    setZkVerified(true);
  };

  const handleOffer = async (remoteOffer, targetRoomId) => {
    setP2pStatus("connecting");
    await pcRef.current.setRemoteDescription(new RTCSessionDescription(remoteOffer));
    const answer = await pcRef.current.createAnswer();
    await pcRef.current.setLocalDescription(answer);

    wsRef.current.send(JSON.stringify({
      type: "answer",
      roomId: targetRoomId,
      senderId: clientId.current,
      payload: answer
    }));
  };

  // 5. Send Payload via WebRTC DataChannel
  const handleSendPayload = () => {
    if (!chatMessage || !dcRef.current || dcRef.current.readyState !== "open") return;

    dcRef.current.send(chatMessage);
    addLog(`Transmitted P2P payload: "${chatMessage}"`);
    setFiles((prev) => [
      ...prev,
      { name: `outgoing_${Date.now()}.txt`, size: `${chatMessage.length} B`, status: "completed" }
    ]);
    setChatMessage("");
  };

  // Mock File Chunking Simulation
  const handleSimulateFileStream = () => {
    if (!dcRef.current || dcRef.current.readyState !== "open") {
      alert("Connect peers via WebRTC first!");
      return;
    }
    setTransferProgress(0);
    let p = 0;
    const interval = setInterval(() => {
      p += 20;
      setTransferProgress(p);
      if (p >= 100) {
        clearInterval(interval);
        dcRef.current.send("SIMULATED_32KB_FILE_BUFFER_TRANSMITTED");
        addLog("32KB file buffer transmitted over WebRTC.");
      }
    }, 200);
  };

  return (
    <div className="min-h-screen bg-black text-zinc-200 font-mono flex flex-col justify-between p-4 md:p-8 selection:bg-emerald-500 selection:text-black">
      
      {/* HUD HEADER */}
      <header className="max-w-6xl mx-auto w-full flex flex-wrap items-center justify-between border-b border-zinc-800/80 pb-5 gap-4">
        <Brand subtitle="Ephemeral Zero-Knowledge Relay Mesh" />

        <div className="flex items-center gap-3">
          <Button 
            variant={devMode ? "primary" : "secondary"} 
            size="sm"
            onClick={() => setDevMode(!devMode)}
          >
            {devMode ? "← Back To Active App" : "⚡ Dev: Inspect All Components"}
          </Button>

          <div className="flex items-center gap-2 px-3 py-1 bg-zinc-950 border border-zinc-800 rounded text-xs">
            <span className={`w-2 h-2 rounded-full ${wsConnected ? 'bg-emerald-400' : 'bg-rose-500'}`} />
            <span className="text-zinc-400">{wsConnected ? "GO RELAY: CONNECTED" : "GO RELAY: OFFLINE"}</span>
          </div>
        </div>
      </header>

      {/* DYNAMIC CONTENT AREA */}
      <main className="max-w-6xl mx-auto w-full my-8 flex-grow">
        {devMode ? (
          /* DEV GALLERY: VIEW EVERY COMPONENT IN ISOLATION */
          <div className="space-y-6">
            <div className="border-b border-zinc-800 pb-3 flex justify-between items-center">
              <div>
                <h2 className="text-sm font-bold text-emerald-400 uppercase tracking-widest">
                  GhostMesh UI Component Registry
                </h2>
                <p className="text-xs text-zinc-500">Live preview of standalone atoms and modules during active development</p>
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
              <Card title="buttons.jsx" badge="Primitive">
                <div className="flex flex-wrap gap-2.5 pt-2">
                  <Button variant="primary">Primary Action</Button>
                  <Button variant="secondary">Secondary</Button>
                  <Button variant="danger">Purge RAM</Button>
                  <Button variant="ghost">Ghost HUD</Button>
                </div>
              </Card>

              <Card title="zk-badge.jsx" badge="Crypto Guard">
                <ZkBadge 
                  geofenceName="Amrita Campus [Auditorium Zone]" 
                  isVerified={true} 
                />
              </Card>

              <Card title="progress-bar.jsx" badge="Feedback">
                <ProgressBar progress={74} label="SCTP 32KB Chunk Streaming" sublabel="RAM Ring Buffer: 14.8 MB / 20.0 MB" />
              </Card>

              <Card title="file-row.jsx" badge="Data Stream">
                <FileRow name="session_manifest.json" size="4.2 KB" status="completed" />
                <FileRow name="encrypted_archive.tar" size="32.1 MB" status="streaming" chunkProgress={62} />
              </Card>
            </div>

            <Card title="empty-state.jsx" badge="Placeholder">
              <EmptyState 
                title="No Memory Blobs Queued"
                description="Drag any file into the window to break it into 32KB memory buffers for direct transmission."
                actionText="Select File"
                onAction={() => {}}
              />
            </Card>
          </div>
        ) : (
          /* STANDARD GHOSTMESH DUAL-NODE RUNTIME VIEW */
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-8">
            
            {/* NODE 1: DESKTOP SENDER */}
            <Card title="Node 01 // Ephemeral Host" badge={roomToken ? "Room Active" : "Standby"} activeBorder={!!roomToken}>
              {roomToken ? (
                <div className="flex flex-col items-center justify-center p-6 bg-zinc-900/30 border border-dashed border-zinc-800/90 rounded-xl my-3">
                  <div className="w-44 h-44 bg-white p-3 rounded-lg flex items-center justify-center shadow-lg">
                    <QRCodeSVG value={roomToken} size={150} level="H" />
                  </div>
                  <div className="mt-4 text-center">
                    <p className="text-[10px] text-zinc-500 uppercase tracking-widest">Active Token</p>
                    <p className="text-lg font-bold text-emerald-400 tracking-widest">{roomToken}</p>
                  </div>
                </div>
              ) : (
                <EmptyState 
                  title="No Active Session"
                  description="Initialize an ephemeral room in Go backend memory to generate pairing QR code."
                  actionText="Generate Room"
                  onAction={handleCreateRoom}
                />
              )}

              {/* Data Stream Controls */}
              <div className="mt-4 pt-4 border-t border-zinc-900 space-y-3">
                <div className="flex gap-2">
                  <input 
                    type="text" 
                    value={chatMessage}
                    onChange={(e) => setChatMessage(e.target.value)}
                    placeholder="Send in-memory P2P payload..."
                    className="bg-zinc-900 border border-zinc-800 rounded px-3 py-1.5 text-xs text-zinc-200 flex-grow focus:outline-none focus:border-emerald-500"
                  />
                  <Button size="sm" variant="primary" onClick={handleSendPayload}>
                    Send P2P
                  </Button>
                </div>

                <Button size="sm" variant="secondary" className="w-full" onClick={handleSimulateFileStream}>
                  Simulate 32KB Chunk Stream
                </Button>

                {transferProgress > 0 && (
                  <ProgressBar progress={transferProgress} label="SCTP DataChannel Streaming" />
                )}
              </div>
            </Card>

            {/* NODE 2: MOBILE PEER */}
            <Card title="Node 02 // Proximity Peer" badge={p2pStatus === "connected" ? "P2P ONLINE" : "Awaiting Pairing"}>
              <div className="space-y-4 my-2">
                <div className="flex gap-2">
                  <input 
                    type="text" 
                    value={joinInputRoom}
                    onChange={(e) => setJoinInputRoom(e.target.value)}
                    placeholder="Enter Room Token (e.g. GM-101)"
                    className="bg-zinc-900 border border-zinc-800 rounded px-3 py-2 text-xs text-zinc-200 flex-grow focus:outline-none focus:border-sky-500"
                  />
                  <Button size="sm" variant="primary" onClick={handleJoinRoom}>
                    Verify & Join
                  </Button>
                </div>

                <ZkBadge 
                  geofenceName="Auditorium Perimeter [100m Zone]"
                  isVerified={zkVerified}
                />

                {/* Transfer History / Active Files */}
                <div className="pt-2">
                  <span className="text-[10px] text-zinc-500 uppercase tracking-widest block mb-1">Volatile In-Memory Payloads</span>
                  {files.length === 0 ? (
                    <p className="text-[11px] text-zinc-600 italic">No payloads received yet.</p>
                  ) : (
                    files.map((f, i) => (
                      <FileRow key={i} name={f.name} size={f.size} status={f.status} />
                    ))
                  )}
                </div>
              </div>

              <div className="mt-4 pt-3 border-t border-zinc-900 flex justify-between text-[11px] text-zinc-500">
                <span>Direct DataChannel:</span>
                <span className={p2pStatus === "connected" ? "text-emerald-400 font-bold" : "text-zinc-600"}>
                  {p2pStatus.toUpperCase()}
                </span>
              </div>
            </Card>

          </div>
        )}
      </main>

      {/* PROTOCOL TELEMETRY FOOTER */}
      <footer className="max-w-6xl mx-auto w-full border border-zinc-800 bg-zinc-950/80 rounded-xl p-4 backdrop-blur-md">
        <div className="flex justify-between items-center mb-2 pb-2 border-b border-zinc-900 text-[10px] text-zinc-500 uppercase tracking-wider">
          <span>Go Blind Signaling Relays</span>
          <span className="text-zinc-600">STUN: stun.l.google.com:19302</span>
        </div>
        <div className="space-y-1 text-[11px] text-zinc-500 font-mono max-h-24 overflow-y-auto">
          {logs.length === 0 ? (
            <p>[SYSTEM] Awaiting client operations...</p>
          ) : (
            logs.map((log, idx) => (
              <p key={idx} className={log.includes("OPEN") || log.includes("admitted") ? "text-emerald-400" : ""}>
                {log}
              </p>
            ))
          )}
        </div>
      </footer>

    </div>
  );
};