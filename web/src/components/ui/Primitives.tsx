import React, { useEffect, useState } from 'react';
import { ChevronDown, X } from 'lucide-react';
import { buildMediaURL } from '../../lib/api';

/* 1. Deterministic Jewel-Tinted Avatar (Attio / Feishu Desktop style) */
const AVATAR_PALETTES = [
  'bg-gradient-to-br from-blue-500 to-indigo-600 text-white',
  'bg-gradient-to-br from-violet-500 to-purple-600 text-white',
  'bg-gradient-to-br from-cyan-500 to-blue-600 text-white',
  'bg-gradient-to-br from-emerald-500 to-teal-600 text-white',
  'bg-gradient-to-br from-amber-500 to-orange-600 text-white',
  'bg-gradient-to-br from-rose-500 to-pink-600 text-white',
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
          className={`${sizeCls} object-cover bg-[#E2E8F0] dark:bg-[#1E293B] shadow-sm ring-1 ring-black/[0.08] dark:ring-white/15 select-none`}
        />
      ) : (
        <div
          className={`${sizeCls} ${palette} font-semibold flex items-center justify-center shadow-sm ring-1 ring-inset ring-white/25 select-none`}
        >
          {initials}
        </div>
      )}
      {badge && (
        <span className="absolute -bottom-1 -right-1 px-1 py-px rounded bg-white dark:bg-[#1E293B] border border-[#CBD5E1] dark:border-[#334155] text-[9.5px] font-mono font-bold text-[#334155] dark:text-[#E2E8F0] leading-none shadow-sm">
          {badge}
        </span>
      )}
      {online !== undefined && !badge && (
        <span
          className={`absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 rounded-full ring-2 ring-white dark:ring-[#121826] ${
            online ? 'bg-emerald-500' : 'bg-slate-300 dark:bg-slate-600'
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
      className={`relative inline-flex h-[22px] w-[40px] shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-[#2563EB]/30 disabled:opacity-50 disabled:cursor-not-allowed ${
        checked ? 'bg-[#2563EB]' : 'bg-[#CBD5E1] dark:bg-[#334155]'
      }`}
    >
      <span
        className={`pointer-events-none inline-block h-[18px] w-[18px] transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out ${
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
          compact ? 'h-8 pl-2.5 pr-7 text-xs rounded-lg' : 'h-10 pl-3.5 pr-9 text-[13.5px] rounded-lg'
        } border border-[#CBD5E1]/90 dark:border-[#2A3548] bg-white dark:bg-[#0D121D] text-[#0F172A] dark:text-[#F1F5F9] font-medium hover:border-[#94A3B8] dark:hover:border-[#3B4963] focus:outline-none focus:border-[#2563EB] focus:ring-[3px] focus:ring-[#2563EB]/15 transition-all cursor-pointer disabled:opacity-50 ${className}`}
      >
        {children}
      </select>
      <ChevronDown
        className={`pointer-events-none text-[#64748B] absolute ${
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
  const styles: Record<BadgeVariant, string> = {
    blue: 'bg-[#EFF6FF] text-[#1D4ED8] border-[#BFDBFE] dark:bg-[#1E3A8A]/35 dark:text-[#93C5FD] dark:border-[#1E40AF]',
    emerald:
      'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/50 dark:text-emerald-300 dark:border-emerald-800/70',
    amber:
      'bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-950/50 dark:text-amber-300 dark:border-amber-800/70',
    rose: 'bg-rose-50 text-rose-700 border-rose-200 dark:bg-rose-950/50 dark:text-rose-300 dark:border-rose-800/70',
    violet:
      'bg-violet-50 text-violet-700 border-violet-200 dark:bg-violet-950/50 dark:text-violet-300 dark:border-violet-800/70',
    neutral:
      'bg-[#F1F5F9] text-[#475569] border-[#E2E8F0] dark:bg-[#1E293B] dark:text-[#94A3B8] dark:border-[#334155]',
  };

  const dotColors: Record<BadgeVariant, string> = {
    blue: 'bg-[#2563EB] dark:bg-[#60A5FA]',
    emerald: 'bg-emerald-500',
    amber: 'bg-amber-500',
    rose: 'bg-rose-500',
    violet: 'bg-violet-500',
    neutral: 'bg-slate-400',
  };

  return (
    <span
      className={`whitespace-nowrap shrink-0 inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md border text-xs font-medium ${styles[variant]} ${className}`}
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
      className={`inline-flex items-center p-1 rounded-lg bg-[#EEF2F6] dark:bg-[#0D121D] border border-[#E2E8F0]/80 dark:border-[#222B3C] ${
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
            className={`whitespace-nowrap rounded-md font-medium transition-all flex items-center gap-1.5 ${
              size === 'sm' ? 'h-7 px-2.5 text-xs' : 'h-8 px-3.5 text-[13px]'
            } ${
              active
                ? 'bg-white dark:bg-[#1E293B] text-[#0F172A] dark:text-white shadow-sm ring-1 ring-black/[0.04]'
                : 'text-[#64748B] dark:text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white'
            }`}
          >
            <span>{opt.label}</span>
            {opt.count !== undefined && (
              <span
                className={`font-mono text-[11px] px-1.5 py-px rounded ${
                  active
                    ? 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#2563EB]/25 dark:text-[#93C5FD]'
                    : 'bg-black/[0.05] dark:bg-white/[0.06] text-[#64748B]'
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
      className="fixed inset-0 z-[100] bg-slate-900/45 backdrop-blur-[3px] flex items-center justify-center p-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className={`w-full ${maxWidth} ui-float animate-modal overflow-hidden`}
      >
        <div className="px-6 py-4 border-b border-[#E2E8F0] dark:border-[#222B3C] flex items-start justify-between gap-4">
          <div>
            <h3 className="text-[16px] font-semibold text-[#0F172A] dark:text-white">{title}</h3>
            {subtitle && (
              <p className="text-xs text-[#64748B] dark:text-[#94A3B8] mt-0.5">{subtitle}</p>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="p-1.5 rounded-lg text-[#94A3B8] hover:text-[#0F172A] dark:hover:text-white hover:bg-[#F1F5F9] dark:hover:bg-[#1E293B] transition-colors"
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
    blue: 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#1E3A8A]/40 dark:text-[#60A5FA]',
    emerald: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-950/50 dark:text-emerald-400',
    rose: 'bg-rose-50 text-rose-600 dark:bg-rose-950/50 dark:text-rose-400',
    amber: 'bg-amber-50 text-amber-600 dark:bg-amber-950/50 dark:text-amber-400',
  }[tone];

  return (
    <div className="ui-card p-4 flex items-start justify-between gap-3">
      <div className="space-y-1 min-w-0">
        <div className="text-xs font-medium text-[#64748B] dark:text-[#94A3B8]">{label}</div>
        <div className="text-2xl font-semibold tracking-tight font-mono text-[#0F172A] dark:text-white">
          {value}
        </div>
        {hint && (
          <div className="text-xs text-[#64748B] dark:text-[#94A3B8] truncate">{hint}</div>
        )}
      </div>
      <div className={`w-9 h-9 rounded-xl ${iconStyle} flex items-center justify-center shrink-0`}>
        {icon}
      </div>
    </div>
  );
};
