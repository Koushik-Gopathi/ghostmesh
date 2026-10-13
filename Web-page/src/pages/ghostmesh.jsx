import React, { useState } from 'react';
import { 
  ShieldCheck, 
  Wifi, 
  QrCode, 
  Camera, 
  UploadCloud, 
  MapPin, 
  Lock, 
  Terminal, 
  Trash2, 
  Zap 
} from 'lucide-react';

export default function GhostMeshDashboard() {
  const [roomToken] = useState("GM-9824-XK");
  const [activeTab, setActiveTab] = useState("all"); // 'all' | 'host' | 'receiver'

  return (
    <div className="min-h-screen bg-black text-zinc-100 font-mono flex flex-col justify-between p-4 md:p-8 selection:bg-white selection:text-black">
      
      {/* HEADER NAVBAR */}
      <header className="max-w-6xl mx-auto w-full flex flex-wrap items-center justify-between border-b border-zinc-800 pb-5 gap-4">
        <div className="flex items-center space-x-3">
          <div className="w-3 h-3 rounded-full bg-white animate-pulse" />
          <div>
            <div className="flex items-center gap-2">
              <h1 className="text-sm font-bold tracking-widest text-white uppercase">GHOSTMESH</h1>
              <span className="text-[10px] bg-zinc-900 text-zinc-300 px-1.5 py-0.5 rounded border border-zinc-700">V1.0</span>
            </div>
            <p className="text-[11px] text-zinc-500">Zero-Knowledge Ephemeral P2P Network</p>
          </div>
        </div>

        {/* View Switcher for Responsive Testing */}
        <div className="flex items-center bg-zinc-900 border border-zinc-800 rounded-lg p-1 text-xs">
          <button 
            onClick={() => setActiveTab("all")} 
            className={`px-3 py-1 rounded transition ${activeTab === 'all' ? 'bg-zinc-800 text-white' : 'text-zinc-500 hover:text-zinc-300'}`}>
            Split View
          </button>
          <button 
            onClick={() => setActiveTab("host")} 
            className={`px-3 py-1 rounded transition ${activeTab === 'host' ? 'bg-zinc-800 text-white' : 'text-zinc-500 hover:text-zinc-300'}`}>
            Desktop Host
          </button>
          <button 
            onClick={() => setActiveTab("receiver")} 
            className={`px-3 py-1 rounded transition ${activeTab === 'receiver' ? 'bg-zinc-800 text-white' : 'text-zinc-500 hover:text-zinc-300'}`}>
            Mobile Peer
          </button>
        </div>

        <div className="flex items-center gap-3">
          <span className="text-[11px] text-zinc-500 hidden lg:inline">RAM Pipeline: Active (0 Disk I/O)</span>
          <div className="flex items-center gap-1.5 px-3 py-1 bg-zinc-900 border border-zinc-800 rounded text-xs text-zinc-400">
            <Wifi className="w-3 h-3 text-zinc-200" />
            <span>STANDBY</span>
          </div>
        </div>
      </header>

      {/* MAIN VIEWPORT */}
      <main className="max-w-6xl mx-auto w-full grid grid-cols-1 lg:grid-cols-2 gap-8 my-8 flex-grow">
        
        {/* PANEL 1: DESKTOP HOST / SENDER */}
        {(activeTab === "all" || activeTab === "host") && (
          <div className="bg-zinc-950/80 border border-zinc-800 rounded-xl p-6 flex flex-col justify-between backdrop-blur relative overflow-hidden">
            <div>
              <div className="flex justify-between items-center mb-6">
                <div className="flex items-center gap-2">
                  <QrCode className="w-4 h-4 text-zinc-200" />
                  <span className="text-xs uppercase tracking-wider text-zinc-400 font-semibold">Node 01 // Host (Web)</span>
                </div>
                <span className="text-[11px] px-2.5 py-0.5 rounded bg-zinc-900 border border-zinc-700 text-zinc-200 flex items-center gap-1">
                  <Zap className="w-2.5 h-2.5" /> Ready for Peer
                </span>
              </div>

              {/* Dynamic QR Code Mock Box */}
              <div className="flex flex-col items-center justify-center p-8 bg-zinc-900/40 border border-dashed border-zinc-800 rounded-lg">
                <div className="w-48 h-48 bg-white p-3 rounded-lg shadow-2xl flex items-center justify-center">
                  <svg className="w-full h-full text-black" viewBox="0 0 24 24" fill="currentColor">
                    <path d="M2 2h8v8H2V2zm2 2v4h4V4H4zm10-2h8v8h-8V2zm2 2v4h4V4h-4zM2 14h8v8H2v-8zm2 2v4h4v-4H4zm14-2h4v4h-4v-4zm-4 0h2v2h-2v-2zm0 4h2v4h-2v-4zm4 2h2v2h-2v-2zm-6-2h2v2h-2v-2zm2-4h2v2h-2v-2z" />
                  </svg>
                </div>
                
                <div className="mt-5 text-center">
                  <p className="text-[10px] text-zinc-500 uppercase tracking-widest">Ephemeral Room Token</p>
                  <p className="text-lg font-bold text-white tracking-widest mt-0.5">{roomToken}</p>
                  <p className="text-[10px] text-zinc-600 mt-1">Regenerates automatically on connection close</p>
                </div>
              </div>

              {/* In-Memory File Drop Mock */}
              <div className="mt-6 border border-zinc-800/80 rounded-lg p-5 bg-zinc-900/20 text-center hover:border-zinc-700 transition cursor-pointer">
                <UploadCloud className="w-7 h-7 text-zinc-500 mx-auto mb-2" />
                <p className="text-xs text-zinc-300 font-medium">Select or drag file to stream directly</p>
                <p className="text-[10px] text-zinc-600 mt-1">Chunked over WebRTC DataChannel (Never stored in cloud)</p>
              </div>
            </div>

            {/* RAM Footprint Badge */}
            <div className="mt-6 flex items-center justify-between text-[11px] text-zinc-500 pt-4 border-t border-zinc-900">
              <span className="flex items-center gap-1.5">
                <Trash2 className="w-3.5 h-3.5 text-zinc-600" />
                Auto-Purge Strategy
              </span>
              <span className="text-zinc-200 font-mono">100% Volatile RAM</span>
            </div>
          </div>
        )}

        {/* PANEL 2: MOBILE PEER / RECEIVER */}
        {(activeTab === "all" || activeTab === "receiver") && (
          <div className="bg-zinc-950/80 border border-zinc-800 rounded-xl p-6 flex flex-col justify-between backdrop-blur relative overflow-hidden">
            <div>
              <div className="flex justify-between items-center mb-6">
                <div className="flex items-center gap-2">
                  <Camera className="w-4 h-4 text-zinc-300" />
                  <span className="text-xs uppercase tracking-wider text-zinc-400 font-semibold">Node 02 // Peer (Mobile)</span>
                </div>
                <span className="text-[11px] px-2.5 py-0.5 rounded bg-zinc-900 border border-zinc-700 text-zinc-400">
                  Awaiting Handshake
                </span>
              </div>

              {/* Camera Scanner Viewfinder Mock */}
              <div className="w-full h-48 bg-zinc-900/40 border border-zinc-800 rounded-lg relative flex items-center justify-center overflow-hidden">
                <div className="w-36 h-36 border-2 border-white/40 rounded-lg relative flex items-center justify-center">
                  <div className="absolute w-2.5 h-2.5 border-t-2 border-l-2 border-white -top-1 -left-1" />
                  <div className="absolute w-2.5 h-2.5 border-t-2 border-r-2 border-white -top-1 -right-1" />
                  <div className="absolute w-2.5 h-2.5 border-b-2 border-l-2 border-white -bottom-1 -left-1" />
                  <div className="absolute w-2.5 h-2.5 border-b-2 border-r-2 border-white -bottom-1 -right-1" />
                  <span className="text-[10px] text-zinc-300 tracking-widest uppercase font-semibold">Align QR</span>
                </div>
                {/* Horizontal scanline glow */}
                <div className="absolute inset-x-0 h-0.5 bg-gradient-to-r from-transparent via-white to-transparent top-1/2 opacity-40 animate-pulse" />
              </div>

              {/* ZK Provenance Verification Module */}
              <div className="mt-6 bg-zinc-900/30 border border-zinc-800 rounded-lg p-4 space-y-3">
                <div className="flex justify-between items-center">
                  <span className="text-xs font-semibold text-zinc-300 flex items-center gap-1.5">
                    <ShieldCheck className="w-3.5 h-3.5 text-zinc-200" />
                    Zero-Knowledge Geofence
                  </span>
                  <span className="text-[10px] text-zinc-300 bg-zinc-900 px-2 py-0.5 rounded border border-zinc-700">
                    Circom Circuit Ready
                  </span>
                </div>

                <div className="space-y-2 text-[11px]">
                  <div className="flex justify-between text-zinc-500">
                    <span className="flex items-center gap-1">
                      <MapPin className="w-3 h-3 text-zinc-600" /> Bounding Zone:
                    </span>
                    <span className="text-zinc-300">Auditorium [100m Geofence]</span>
                  </div>
                  <div className="flex justify-between text-zinc-500">
                    <span className="flex items-center gap-1">
                      <Lock className="w-3 h-3 text-zinc-600" /> Coordinates:
                    </span>
                    <span className="text-zinc-200 font-mono">Hidden (Private Input)</span>
                  </div>
                  <div className="flex justify-between text-zinc-500">
                    <span>Proof System:</span>
                    <span className="text-zinc-400">zk-SNARK (Groth16 via gnark)</span>
                  </div>
                </div>

                <button className="w-full mt-2 py-2.5 bg-zinc-800 hover:bg-zinc-700 text-zinc-200 text-xs font-semibold rounded-lg transition active:scale-[0.99]">
                  Generate Proof & Connect P2P
                </button>
              </div>
            </div>

            {/* Ephemeral Rule Notice */}
            <div className="mt-4 p-3 rounded-lg border border-zinc-800 bg-zinc-900/30 flex items-center justify-between text-[11px]">
              <span className="text-zinc-400">Zero Persistent Footprint</span>
              <span className="text-zinc-200 font-mono">Auto-Wipe on Disconnect</span>
            </div>
          </div>
        )}

      </main>

      {/* SYSTEM PROTOCOL LOG TERMINAL */}
      <footer className="max-w-6xl mx-auto w-full border border-zinc-800 bg-zinc-950/90 rounded-lg p-4">
        <div className="flex justify-between items-center mb-3 pb-2 border-b border-zinc-900">
          <div className="flex items-center gap-2">
            <Terminal className="w-3.5 h-3.5 text-zinc-500" />
            <span className="text-[10px] font-bold text-zinc-500 uppercase tracking-wider">Protocol & Signaling Telemetry</span>
          </div>
          <span className="text-[10px] text-zinc-600">STUN: stun.l.google.com:19302</span>
        </div>
        
        <div className="space-y-1 text-[11px] text-zinc-500">
          <p><span className="text-zinc-600">[00:00:01]</span> [NET] Ingress listener ready on wss://localhost:8080/ws</p>
          <p><span className="text-zinc-600">[00:00:02]</span> [CRYPTO] gnark Groth16 verification engine loaded in Go backend</p>
          <p><span className="text-zinc-200">[00:00:04]</span> [MESH] Ephemeral room {roomToken} initialized in server volatile memory</p>
          <p><span className="text-zinc-600">[00:00:05]</span> [WAIT] Standing by for peer QR scan and location proof...</p>
        </div>
      </footer>

    </div>
  );
}