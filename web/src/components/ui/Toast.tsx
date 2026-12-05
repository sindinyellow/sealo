import React from 'react';
import { create } from 'zustand';
import { CheckCircle2, AlertCircle, Info, Lock, X, ArrowRight } from 'lucide-react';

export type ToastTone = 'success' | 'error' | 'info' | 'whisper';

interface ToastPushOptions {
  subtitle?: string;
  actionLabel?: string;
  onAction?: () => void;
  durationMs?: number;
}

export interface WhisperToastOptions {
  title: string;
  subtitle?: string;
  actionLabel?: string;
  onAction?: () => void;
  durationMs?: number;
}

interface ToastItem {
  id: string;
  title: string;
  tone: ToastTone;
  subtitle?: string;
  actionLabel?: string;
  onAction?: () => void;
  leaving?: boolean;
}

interface ToastStore {
  items: ToastItem[];
  push: (title: string, tone?: ToastTone, opts?: ToastPushOptions) => void;
  remove: (id: string) => void;
}

export const useToastStore = create<ToastStore>((set) => ({
  items: [],
  push: (title, tone = 'success', opts) => {
    const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    const duration = opts?.durationMs ?? (tone === 'whisper' ? 6500 : 3000);
    set((st) => ({
      items: [
        ...st.items.slice(-3),
        {
          id,
          title,
          tone,
          subtitle: opts?.subtitle,
          actionLabel: opts?.actionLabel,
          onAction: opts?.onAction,
          leaving: false,
        },
      ],
    }));
    setTimeout(() => {
      set((st) => ({
        items: st.items.map((i) => (i.id === id ? { ...i, leaving: true } : i)),
      }));
    }, Math.max(200, duration - 180));
    setTimeout(() => {
      set((st) => ({ items: st.items.filter((i) => i.id !== id) }));
    }, duration);
  },
  remove: (id) => set((st) => ({ items: st.items.filter((i) => i.id !== id) })),
}));

export const toast = {
  success: (msg: string) => useToastStore.getState().push(msg, 'success'),
  error: (msg: string) => useToastStore.getState().push(msg, 'error'),
  info: (msg: string) => useToastStore.getState().push(msg, 'info'),
  whisper: (opts: WhisperToastOptions) =>
    useToastStore.getState().push(opts.title, 'whisper', {
      subtitle: opts.subtitle,
      actionLabel: opts.actionLabel,
      onAction: opts.onAction,
      durationMs: opts.durationMs ?? 6500,
    }),
};

export const ToastViewport: React.FC = () => {
  const items = useToastStore((st) => st.items);
  const remove = useToastStore((st) => st.remove);
  if (items.length === 0) return null;

  return (
    <div className="fixed top-4 inset-x-0 z-[120] flex flex-col items-center gap-2 pointer-events-none px-4">
      {items.map((item) => {
        if (item.tone === 'whisper') {
          return (
            <div
              key={item.id}
              role="status"
              aria-live="polite"
              className={`pointer-events-auto w-full max-w-[min(560px,calc(100vw-2rem))] rounded-lg bg-dark text-dark-fg border border-dark-elevated shadow-soft px-3.5 py-2.5 flex items-center gap-3 ${
                item.leaving ? 'animate-toast-out' : 'animate-toast'
              }`}
            >
              <div className="w-7 h-7 rounded-full bg-amber/20 text-amber flex items-center justify-center shrink-0">
                <Lock className="w-4 h-4" />
              </div>
              <div className="min-w-0 flex-1 space-y-0.5">
                <div className="text-[13px] font-medium text-dark-fg leading-snug truncate">
                  {item.title}
                </div>
                {item.subtitle && (
                  <div className="text-xs text-dark-fg-soft truncate">
                    {item.subtitle}
                  </div>
                )}
              </div>
              {item.actionLabel && item.onAction && (
                <button
                  type="button"
                  onClick={() => {
                    const cb = item.onAction;
                    remove(item.id);
                    cb?.();
                  }}
                  className="h-7 px-2.5 rounded-sm bg-primary hover:bg-primary-active text-primary-foreground text-xs font-medium inline-flex items-center gap-1 transition-colors shrink-0"
                >
                  <span>{item.actionLabel}</span>
                  <ArrowRight className="w-3 h-3" />
                </button>
              )}
              <button
                type="button"
                onClick={() => remove(item.id)}
                title="关闭通知"
                className="p-1 rounded-md text-dark-fg-soft hover:text-dark-fg hover:bg-dark-elevated transition-colors shrink-0"
              >
                <X className="w-3.5 h-3.5" />
              </button>
            </div>
          );
        }

        return (
          <div
            key={item.id}
            role="status"
            aria-live="polite"
            className={`pointer-events-auto w-fit max-w-[min(520px,calc(100vw-2rem))] rounded-lg bg-dark text-dark-fg border border-dark-elevated shadow-soft px-4 py-2.5 flex items-center gap-2 ${
              item.leaving ? 'animate-toast-out' : 'animate-toast'
            }`}
          >
            {item.tone === 'success' && (
              <CheckCircle2 className="w-4 h-4 text-success shrink-0" />
            )}
            {item.tone === 'error' && (
              <AlertCircle className="w-4 h-4 text-[#e07a7a] shrink-0" />
            )}
            {item.tone === 'info' && (
              <Info className="w-4 h-4 text-primary shrink-0" />
            )}
            <span className="text-[13px] font-medium text-dark-fg leading-snug">
              {item.title}
            </span>
          </div>
        );
      })}
    </div>
  );
};
