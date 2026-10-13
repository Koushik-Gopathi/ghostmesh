export const FileRow = ({ 
  name, 
  size, 
  status = 'pending', 
  chunkProgress = 0 
}) => {
  return (
    <div className="bg-zinc-950/80 border border-zinc-800/90 hover:border-zinc-700 rounded-lg p-3 my-2 font-mono text-xs transition">
      <div className="flex justify-between items-center">
        <div className="flex items-center gap-3 truncate max-w-[220px]">
          <div className="w-7 h-7 rounded bg-zinc-900 border border-zinc-800 flex items-center justify-center text-[10px] text-zinc-400 font-bold shrink-0">
            RAW
          </div>
          <div className="truncate">
            <p className="text-zinc-200 truncate font-medium text-[11px]">{name}</p>
            <span className="text-[10px] text-zinc-500">{size} • Volatile RAM</span>
          </div>
        </div>

        <div className="text-right">
          <span className={`text-[10px] uppercase tracking-wider font-semibold px-2 py-0.5 rounded border ${
            status === 'completed' ? 'text-white bg-zinc-800 border-zinc-500' :
            status === 'streaming' ? 'text-zinc-200 bg-zinc-900 border-zinc-600 animate-pulse' :
            status === 'purged' ? 'text-zinc-400 bg-zinc-950 border-zinc-700' : 
            'text-zinc-500 bg-zinc-900 border-zinc-800'
          }`}>
            {status === 'streaming' ? `Streaming ${chunkProgress}%` : status}
          </span>
        </div>
      </div>
    </div>
  );
};