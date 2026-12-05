import React, { useMemo, useState } from 'react';
import { Search, X } from 'lucide-react';
import {
  ALL_EMOJI_ENTRIES,
  EMOJI_CATEGORIES,
  EmojiCategoryId,
  getRecentEmojis,
  recordRecentEmoji,
} from '../lib/emojiData';

interface EmojiPickerPopoverProps {
  onSelect: (emoji: string) => void;
  className?: string;
  title?: string;
}

export const EmojiPickerPopover: React.FC<EmojiPickerPopoverProps> = ({
  onSelect,
  className = '',
  title = '选择表情',
}) => {
  const [activeCategory, setActiveCategory] = useState<EmojiCategoryId>('recent');
  const [query, setQuery] = useState('');
  const [recentEmojis, setRecentEmojis] = useState<string[]>(() => getRecentEmojis());

  const searchResults = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return [];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const item of ALL_EMOJI_ENTRIES) {
      if (seen.has(item.emoji)) continue;
      if (item.emoji.includes(q) || item.keywords.toLowerCase().includes(q)) {
        seen.add(item.emoji);
        out.push(item.emoji);
      }
    }
    return out;
  }, [query]);

  const activeCategoryMeta = useMemo(
    () => EMOJI_CATEGORIES.find((c) => c.id === activeCategory) || EMOJI_CATEGORIES[0],
    [activeCategory]
  );

  const displayedEmojis = useMemo(() => {
    if (query.trim()) return searchResults;
    if (activeCategory === 'recent') return recentEmojis;
    return activeCategoryMeta.items.map((it) => it.emoji);
  }, [query, searchResults, activeCategory, recentEmojis, activeCategoryMeta]);

  const handlePick = (emoji: string) => {
    const updated = recordRecentEmoji(emoji);
    setRecentEmojis(updated);
    onSelect(emoji);
  };

  return (
    <div
      onMouseDown={(e) => e.stopPropagation()}
      className={`w-[320px] rounded-xl ui-float p-2.5 z-50 select-none ${className}`}
    >
      <div className="flex items-center justify-between px-1 pb-2">
        <span className="text-xs font-semibold text-body">{title}</span>
        <span className="text-[11px] text-muted-soft">
          {query.trim() ? `搜索结果 (${displayedEmojis.length})` : activeCategoryMeta.label}
        </span>
      </div>

      {/* 中英文搜索框 */}
      <div className="relative mb-2">
        <Search className="w-3.5 h-3.5 text-muted-soft absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          type="text"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="搜索表情（如：赞、成交、ok、ship）..."
          className="w-full h-7 pl-8 pr-7 text-xs rounded-lg border border-border bg-secondary text-foreground placeholder:text-muted-soft focus:outline-none focus:border-primary"
        />
        {query && (
          <button
            type="button"
            onClick={() => setQuery('')}
            className="absolute right-1.5 top-1/2 -translate-y-1/2 p-0.5 rounded text-muted-soft hover:text-body"
            title="清空搜索"
          >
            <X className="w-3 h-3" />
          </button>
        )}
      </div>

      {/* 分类标签栏 */}
      {!query.trim() && (
        <div className="grid grid-cols-7 gap-1 pb-2 mb-2 border-b border-border/80">
          {EMOJI_CATEGORIES.map((cat) => {
            const active = activeCategory === cat.id;
            return (
              <button
                key={cat.id}
                type="button"
                onClick={() => setActiveCategory(cat.id)}
                title={cat.label}
                className={`h-7 rounded-lg text-[15px] flex items-center justify-center transition-colors ${
                  active
                    ? 'bg-accent ring-1 ring-primary/40'
                    : 'hover:bg-secondary'
                }`}
              >
                <span>{cat.icon}</span>
              </button>
            );
          })}
        </div>
      )}

      {/* 表情网格 */}
      <div className="max-h-[208px] overflow-y-auto pr-0.5">
        {displayedEmojis.length === 0 ? (
          <div className="py-8 text-center text-xs text-muted-soft">
            未找到匹配表情，可换个关键词试试
          </div>
        ) : (
          <div className="grid grid-cols-8 gap-1">
            {displayedEmojis.map((emoji, idx) => (
              <button
                key={`${emoji}-${idx}`}
                type="button"
                onClick={() => handlePick(emoji)}
                className="h-8 w-full rounded-lg text-[20px] leading-none flex items-center justify-center hover:bg-secondary active:scale-90 transition-all"
              >
                {emoji}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};
