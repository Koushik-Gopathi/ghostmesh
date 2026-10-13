export const Button = ({ 
  children, 
  variant = 'primary', 
  size = 'md',
  glowing = false,
  className = '', 
  ...props 
}) => {
  const baseStyles = "relative font-mono font-semibold tracking-wider uppercase transition-all duration-200 flex items-center justify-center gap-2 select-none active:scale-[0.98] disabled:opacity-40 disabled:pointer-events-none rounded-lg";
  
  const sizeStyles = {
    sm: "px-3 py-1.5 text-[11px]",
    md: "px-4 py-2 text-xs",
    lg: "px-6 py-3 text-sm"
  }[size];

  const variantStyles = {
    primary: "bg-white hover:bg-zinc-200 text-zinc-950 shadow-[0_0_20px_rgba(255,255,255,0.12)] hover:shadow-[0_0_25px_rgba(255,255,255,0.2)] border border-white/70",
    secondary: "bg-zinc-900/90 hover:bg-zinc-800 text-zinc-200 border border-zinc-700/60 hover:border-zinc-500",
    danger: "bg-zinc-900 hover:bg-zinc-800 text-zinc-200 border border-zinc-700 hover:shadow-[0_0_15px_rgba(255,255,255,0.08)]",
    ghost: "bg-transparent hover:bg-zinc-900 text-zinc-400 hover:text-zinc-100 border border-transparent hover:border-zinc-800"
  }[variant];

  return (
    <button 
      className={`${baseStyles} ${sizeStyles} ${variantStyles} ${glowing ? 'animate-pulse' : ''} ${className}`}
      {...props}
    >
      {children}
    </button>
  );
};