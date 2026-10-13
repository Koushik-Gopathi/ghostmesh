export const ProgressBar = ({ 
  progress = 0, 
  label = "WebRTC SCTP DataChannel Buffer", 
  sublabel 
}) => {
  const clamped = Math.min(100, Math.max(0, progress));

  return (
    <div className="w-full font-mono text-xs my-3">
      <div className="flex justify-between text-[11px] mb-1.5 text-zinc-400 tracking-wider">
        <span className="uppercase text-zinc-500">{label}</span>
        <span className="text-white font-bold">{clamped}%</span>
      </div>
      <div className="w-full bg-zinc-900/90 h-2 rounded-full overflow-hidden border border-zinc-800 p-0.5">
        <div 
          className="bg-gradient-to-r from-zinc-500 to-white h-full rounded-full transition-all duration-300 ease-out shadow-[0_0_12px_rgba(255,255,255,0.25)]"
          style={{ width: `${clamped}%` }}
        />
      </div>
      {sublabel && (
        <span className="text-[10px] text-zinc-600 block mt-1 tracking-tight">{sublabel}</span>
      )}
    </div>
  );
};