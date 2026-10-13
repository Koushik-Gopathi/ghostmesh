export const ZkBadge = ({
  geofenceName,
  isVerified = false,
  algorithm = "zk-SNARK Groth16"
}) => {
  return (
    <div className="bg-zinc-900/40 border border-zinc-800/80 rounded-lg p-3.5 space-y-2 font-mono text-xs">
      <div className="flex justify-between items-center">
        <span className="text-zinc-400 text-[11px] uppercase tracking-wider">Provenance Gate</span>
        <span className={`text-[10px] px-2 py-0.5 rounded font-semibold uppercase border ${
          isVerified 
            ? 'text-white bg-zinc-800 border-zinc-500' 
            : 'text-zinc-300 bg-zinc-900 border-zinc-600'
        }`}>
          {isVerified ? "Proof Validated" : "Verification Pending"}
        </span>
      </div>

      <div className="space-y-1 text-[11px] pt-1">
        <div className="flex justify-between text-zinc-500">
          <span>Boundary:</span>
          <span className="text-zinc-300 font-semibold">{geofenceName}</span>
        </div>
        <div className="flex justify-between text-zinc-500">
          <span>GPS Telemetry:</span>
          <span className="text-zinc-200">Zero-Knowledge (Encrypted)</span>
        </div>
        <div className="flex justify-between text-zinc-500">
          <span>Proof Circuit:</span>
          <span className="text-zinc-400">{algorithm}</span>
        </div>
      </div>
    </div>
  );
};