export const EmptyState = ({
  title,
  description,
  actionText,
  onAction,
  iconSymbol = "∅"
}) => {
  return (
    <div className="border border-dashed border-zinc-800 hover:border-zinc-700/80 rounded-xl p-8 text-center bg-zinc-900/20 font-mono transition-colors">
      <div className="w-12 h-12 rounded-xl bg-zinc-900 border border-zinc-800 mx-auto flex items-center justify-center text-zinc-500 mb-4 text-base shadow-inner">
        {iconSymbol}
      </div>
      <p className="text-xs text-zinc-200 font-bold uppercase tracking-wider">{title}</p>
      <p className="text-[11px] text-zinc-500 mt-1 max-w-sm mx-auto leading-relaxed">{description}</p>
      {actionText && onAction && (
        <button 
          onClick={onAction}
          className="mt-4 px-4 py-1.5 bg-zinc-900 border border-zinc-700 hover:border-zinc-400 hover:text-white text-xs text-zinc-300 rounded-lg transition"
        >
          {actionText}
        </button>
      )}
    </div>
  );
};