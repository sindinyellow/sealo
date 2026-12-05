import React, { useEffect, useState } from 'react';
import { ChevronDown, X } from 'lucide-react';
import { buildMediaURL } from '../../lib/api';

/* 1. Deterministic warm-tone Avatar */
const AVATAR_PALETTES = [
  // Warm, flat, low-saturation tones that sit on the cream canvas (no gradients)
  'bg-[#cc785c] text-white',
  'bg-[#3d3d3a] text-[#faf9f5]',
  'bg-[#5db8a6] text-white',
  'bg-[#e8a55a] text-[#141413]',
  'bg-[#8e8b82] text-white',
  'bg-[#a9583e] text-white',
];

function hashName(str: string): number {
  let h = 0;
  for (let i = 0; i < str.length; i++) {
    h = (h << 5) - h + str.charCodeAt(i);
    h |= 0;
  }
  return Math.abs(h);
}

export const Avatar: React.FC<{
  name: string;
  src?: string;
  size?: 'xs' | 'sm' | 'md' | 'lg';
  badge?: string;
  online?: boolean;
  onClick?: () => void;
}> = ({ name, src, size = 'md', badge, online, onClick }) => {
  const [imgFailed, setImgFailed] = useState(false);
  const resolvedSrc = buildMediaURL(src);

  useEffect(() => {
    setImgFailed(false);
  }, [resolvedSrc]);

  const clean = (name || 'S').trim();
  const initials = /^[\u4e00-\u9fa5]/.test(clean)
    ? clean.slice(0, 1)
    : clean.slice(0, 2).toUpperCase();
  const palette = AVATAR_PALETTES[hashName(clean) % AVATAR_PALETTES.length];

  const sizeCls =
    size === 'xs'
      ? 'w-6 h-6 text-[11px] rounded-md'
      : size === 'sm'
      ? 'w-8 h-8 text-xs rounded-lg'
      : size === 'lg'
      ? 'w-11 h-11 text-[15px] rounded-xl'
      : 'w-9 h-9 text-[13px] rounded-xl';

  const showPhoto = Boolean(resolvedSrc && resolvedSrc.trim() && !imgFailed);

  return (
    <div
      onClick={showPhoto && onClick ? onClick : undefined}
      title={showPhoto && onClick ? '点击查看高清头像' : undefined}
      className={`relative inline-flex shrink-0 ${
        showPhoto && onClick ? 'cursor-zoom-in' : ''
      }`}
    >
      {showPhoto ? (
        <img
          src={resolvedSrc}
          alt={clean}
          onError={() => setImgFailed(true)}
          className={`${sizeCls} object-cover bg-accent ring-1 ring-border select-none`}
        />
      ) : (
        <div
          className={`${sizeCls} ${palette} font-semibold flex items-center justify-center select-none`}
        >
          {initials}
        </div>
      )}
      {badge && (
        <span className="absolute -bottom-1 -right-1 px-1 py-px rounded bg-background border border-input text-[9.5px] font-mono font-bold text-body leading-none">
          {badge}
        </span>
      )}
      {online !== undefined && !badge && (
        <span
          className={`absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 rounded-full ring-2 ring-background ${
            online ? 'bg-success' : 'bg-muted-soft'
          }`}
        />
      )}
    </div>
  );
};

/* 2. Tactile Animated Switch (Replaces raw browser checkboxes) */
export const Switch: React.FC<{
  checked: boolean;
  onChange: (next: boolean) => void;
  disabled?: boolean;
  label?: string;
}> = ({ checked, onChange, disabled, label }) => {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className={`relative inline-flex h-[22px] w-[40px] shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary/30 disabled:opacity-50 disabled:cursor-not-allowed ${
        checked ? 'bg-primary' : 'bg-input'
      }`}
    >
      <span
        className={`pointer-events-none inline-block h-[18px] w-[18px] transform rounded-full bg-background shadow-soft ring-0 transition duration-200 ease-in-out ${
          checked ? 'translate-x-[18px]' : 'translate-x-0'
        }`}
      />
    </button>
  );
};

/* 3. Custom Styled Select with Crisp Chevron */
export const SelectField: React.FC<
  React.SelectHTMLAttributes<HTMLSelectElement> & { compact?: boolean }
> = ({ compact, className = '', children, ...rest }) => {
  return (
    <div className="relative inline-flex items-center w-full">
      <select
        {...rest}
        className={`appearance-none w-full ${
          compact ? 'h-8 pl-2.5 pr-7 text-xs rounded-sm' : 'h-10 pl-3.5 pr-9 text-[13.5px] rounded-md'
        } border border-input bg-background text-foreground font-medium hover:border-muted-soft focus:outline-none focus:border-primary focus:ring-[3px] focus:ring-primary/15 transition-all cursor-pointer disabled:opacity-50 ${className}`}
      >
        {children}
      </select>
      <ChevronDown
        className={`pointer-events-none text-muted-foreground absolute ${
          compact ? 'right-2 w-3.5 h-3.5' : 'right-3 w-4 h-4'
        }`}
      />
    </div>
  );
};

/* 4. Semantic Status Badge */
export type BadgeVariant = 'blue' | 'emerald' | 'amber' | 'rose' | 'violet' | 'neutral';

export const Badge: React.FC<{
  variant?: BadgeVariant;
  dot?: boolean;
  children: React.ReactNode;
  className?: string;
}> = ({ variant = 'neutral', dot, children, className = '' }) => {
  // Neutral surfaces + hairline; colour lives in the dot/text only (status semantics).
  const styles: Record<BadgeVariant, string> = {
    blue: 'bg-accent/70 text-foreground border-border',
    emerald:
      'bg-emerald-50 text-emerald-800 border-emerald-200/80 dark:bg-emerald-950/40 dark:text-emerald-300 dark:border-emerald-900/70',
    amber:
      'bg-amber-50 text-amber-800 border-amber-200/80 dark:bg-amber-950/40 dark:text-amber-300 dark:border-amber-900/70',
    rose: 'bg-rose-50 text-rose-700 border-rose-200/80 dark:bg-rose-950/40 dark:text-rose-300 dark:border-rose-900/70',
    violet: 'bg-card text-body border-border',
    neutral: 'bg-secondary text-body border-border',
  };

  const dotColors: Record<BadgeVariant, string> = {
    blue: 'bg-primary',
    emerald: 'bg-success',
    amber: 'bg-amber',
    rose: 'bg-destructive',
    violet: 'bg-teal',
    neutral: 'bg-muted-soft',
  };

  return (
    <span
      className={`whitespace-nowrap shrink-0 inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full border text-xs font-medium ${styles[variant]} ${className}`}
    >
      {dot && <span className={`w-1.5 h-1.5 rounded-full ${dotColors[variant]}`} />}
      {children}
    </span>
  );
};

/* 5. Segmented Control / Filter Tabs */
export function SegmentedTabs<T extends string>({
  options,
  value,
  onChange,
  size = 'md',
}: {
  options: { value: T; label: string; count?: number }[];
  value: T;
  onChange: (val: T) => void;
  size?: 'sm' | 'md';
}) {
  return (
    <div
      className={`inline-flex items-center p-1 rounded-md bg-secondary border border-border ${
        size === 'sm' ? 'gap-0.5' : 'gap-1'
      }`}
    >
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            onClick={() => onChange(opt.value)}
            className={`whitespace-nowrap rounded-sm font-medium transition-colors flex items-center gap-1.5 ${
              size === 'sm' ? 'h-7 px-2.5 text-xs' : 'h-8 px-3.5 text-[13px]'
            } ${
              active
                ? 'bg-background text-foreground ring-1 ring-border'
                : 'text-muted-foreground hover:text-foreground'
            }`}
          >
            <span>{opt.label}</span>
            {opt.count !== undefined && (
              <span
                className={`font-mono text-[11px] px-1.5 py-px rounded ${
                  active
                    ? 'bg-accent text-foreground'
                    : 'bg-foreground/[0.05] text-muted-foreground'
                }`}
              >
                {opt.count}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}

/* 6. Crisp Dialog Modal (Esc & Backdrop Close) */
export const Modal: React.FC<{
  open: boolean;
  onClose: () => void;
  title: string;
  subtitle?: string;
  children: React.ReactNode;
  maxWidth?: string;
}> = ({ open, onClose, title, subtitle, children, maxWidth = 'max-w-lg' }) => {
  useEffect(() => {
    if (!open) return;
    const handler = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', handler);
    return () => window.removeEventListener('keydown', handler);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      onClick={onClose}
      className="fixed inset-0 z-[100] bg-[#141413]/40 flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className={`w-full ${maxWidth} ui-float animate-modal overflow-hidden`}
      >
        <div className="px-6 pt-5 pb-4 border-b border-border flex items-start justify-between gap-4">
          <div>
            <h3 className="font-serif text-[22px] leading-tight tracking-[-0.01em] font-normal text-foreground">{title}</h3>
            {subtitle && (
              <p className="text-[13px] text-muted-foreground mt-1">{subtitle}</p>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-muted-soft hover:text-foreground hover:bg-secondary transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
        <div className="p-6">{children}</div>
      </div>
    </div>
  );
};

/* 7. Executive KPI Metric Card */
export const StatCard: React.FC<{
  label: string;
  value: React.ReactNode;
  hint?: string;
  icon: React.ReactNode;
  tone?: 'blue' | 'emerald' | 'rose' | 'amber';
}> = ({ label, value, hint, icon, tone = 'blue' }) => {
  const iconStyle = {
    blue: 'bg-accent text-primary',
    emerald: 'bg-accent text-emerald-700 dark:text-emerald-400',
    rose: 'bg-accent text-rose-600 dark:text-rose-400',
    amber: 'bg-accent text-amber-700 dark:text-amber-400',
}[tone];

  return (
    <div className="rounded-lg bg-card p-5 flex items-start justify-between gap-3">
      <div className="space-y-1 min-w-0">
        <div className="text-xs font-medium text-muted-foreground">{label}</div>
        <div
          className={`font-serif font-normal text-foreground lining-nums tabular-nums leading-none pt-1 ${
            typeof value === 'string' && value.length > 6
              ? 'text-[20px] tracking-[-0.01em] leading-tight'
              : 'text-[32px] tracking-[-0.02em]'
          }`}
        >
          {value}
        </div>
        {hint && (
          <div className="text-xs text-muted-foreground truncate">{hint}</div>
        )}
      </div>
      <div className={`w-9 h-9 rounded-full ${iconStyle} flex items-center justify-center shrink-0`}>
        {icon}
      </div>
    </div>
  );
};
