export const Brand = ({ 
  subtitle = "Zero-Knowledge Ephemeral P2P Relay", 
  size = 'md' 
}) => {
  const titleSize = size === 'sm' ? 'text-xs' : size === 'lg' ? 'text-xl' : 'text-sm';

  return (
    <div className="flex items-center gap-3">
      {/* Dual Ring HUD Indicator */}
      <div className="relative flex items-center justify-center w-6 h-6">
        <span className="absolute w-full h-full rounded-full border border-white/40 animate-ping opacity-75" />
        <span className="w-2.5 h-2.5 rounded-full bg-white shadow-[0_0_12px_rgba(255,255,255,0.5)]" />
      </div>

      <div>
        <div className="flex items-center gap-2">
          <span className={`font-mono font-black tracking-[0.25em] text-transparent bg-clip-text bg-gradient-to-r from-white to-zinc-400 uppercase ${titleSize}`}>
            GHOSTMESH
          </span>
          <span className="text-[9px] font-mono font-bold tracking-widest bg-zinc-900 text-zinc-300 px-1.5 py-0.5 rounded border border-zinc-700 shadow-inner">
            ZK-SCTP
          </span>
        </div>
        {subtitle && (
          <p className="text-[10px] text-zinc-500 font-mono tracking-tight">{subtitle}</p>
        )}
      </div>
    </div>
  );
};