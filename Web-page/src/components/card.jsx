export const Card = ({ 
  title, 
  badge, 
  children, 
  className = '',
  activeBorder = false
}) => {
  return (
    <div className={`ui-card relative bg-zinc-950/70 border ${activeBorder ? 'border-white/40 shadow-[0_0_20px_rgba(255,255,255,0.08)]' : 'border-zinc-800/80'} rounded-xl p-6 backdrop-blur-md transition-all duration-300 hover:border-zinc-600 font-mono ${className}`}>
      {/* HUD Corner Accents */}
      <span className="absolute top-0 left-0 w-2 h-2 border-t-2 border-l-2 border-zinc-500 rounded-tl-sm" />
      <span className="absolute top-0 right-0 w-2 h-2 border-t-2 border-r-2 border-zinc-500 rounded-tr-sm" />
      <span className="absolute bottom-0 left-0 w-2 h-2 border-b-2 border-l-2 border-zinc-500 rounded-bl-sm" />
      <span className="absolute bottom-0 right-0 w-2 h-2 border-b-2 border-r-2 border-zinc-500 rounded-br-sm" />

      {(title || badge) && (
        <div className="flex justify-between items-center mb-5 pb-3 border-b border-zinc-900">
          {title && (
            <div className="flex items-center gap-2">
              <span className="w-1.5 h-3 bg-zinc-400 rounded-sm" />
              <span className="text-xs uppercase tracking-[0.15em] text-zinc-300 font-bold">
                {title}
              </span>
            </div>
          )}
          {badge && (
            <span className="text-[10px] text-zinc-300 bg-zinc-900 border border-zinc-700 px-2 py-0.5 rounded tracking-widest font-semibold uppercase">
              {badge}
            </span>
          )}
        </div>
      )}
      <div>{children}</div>
    </div>
  );
};