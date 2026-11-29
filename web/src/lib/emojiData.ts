export const QUICK_REACTION_EMOJIS = ['👍', '❤️', '😂', '😮', '😢', '🙏'] as const;

export type EmojiCategoryId =
  | 'recent'
  | 'smileys'
  | 'gestures'
  | 'business'
  | 'hearts'
  | 'animals'
  | 'food';

export interface EmojiEntry {
  emoji: string;
  keywords: string;
}

export interface EmojiCategoryMeta {
  id: EmojiCategoryId;
  label: string;
  icon: string;
  items: EmojiEntry[];
}

const RECENT_STORAGE_KEY = 'sealo_recent_emojis_v1';
const DEFAULT_RECENT_EMOJIS = ['👍', '❤️', '😂', '🙏', '🤝', '🎉', '👌', '😊', '🔥', '📦', '✅', '🚀'];
const MAX_RECENT_EMOJIS = 24;

export const EMOJI_CATEGORIES: EmojiCategoryMeta[] = [
  {
    id: 'recent',
    label: '最近常用',
    icon: '🕒',
    items: [],
  },
  {
    id: 'smileys',
    label: '笑脸情绪',
    icon: '😊',
    items: [
      { emoji: '😀', keywords: '开心 微笑 笑脸 smile grin happy' },
      { emoji: '😃', keywords: '大笑 高兴 smile happy joy' },
      { emoji: '😄', keywords: '开心 笑哈哈 laugh happy' },
      { emoji: '😁', keywords: '露齿笑 得意 grin smile' },
      { emoji: '😆', keywords: '哈哈 大笑 laugh haha' },
      { emoji: '😅', keywords: '尴尬 擦汗 苦笑 sweat awkward' },
      { emoji: '🤣', keywords: '笑哭 爆笑 rofl lol' },
      { emoji: '😂', keywords: '笑哭 开心 joy tears laugh' },
      { emoji: '🙂', keywords: '微笑 礼貌 slight smile' },
      { emoji: '😉', keywords: '眨眼 俏皮 wink' },
      { emoji: '😊', keywords: '羞涩 微笑 感谢 blush warm smile' },
      { emoji: '😇', keywords: '天使 善良 angel halo' },
      { emoji: '🥰', keywords: '喜爱 宠爱 love hearts' },
      { emoji: '😍', keywords: '花痴 喜欢 太棒了 heart eyes love' },
      { emoji: '🤩', keywords: '崇拜 惊艳 太赞了 star struck wow' },
      { emoji: '😘', keywords: '飞吻 亲亲 kiss love' },
      { emoji: '😋', keywords: '好吃 开心 yum' },
      { emoji: '😛', keywords: '吐舌 调皮 tongue' },
      { emoji: '😜', keywords: '挤眼 吐舌 俏皮 wink tongue' },
      { emoji: '🤗', keywords: '拥抱 欢迎 热情 hug welcome' },
      { emoji: '🤭', keywords: '偷笑 捂嘴 giggle' },
      { emoji: '🤫', keywords: '安静 嘘 shh secret' },
      { emoji: '🤔', keywords: '思考 考虑 想想 think hmm' },
      { emoji: '🫡', keywords: '敬礼 收到 遵命 salute yes sir' },
      { emoji: '🤨', keywords: '挑眉 疑惑 raised eyebrow' },
      { emoji: '😐', keywords: '无语 平静 neutral' },
      { emoji: '😏', keywords: '坏笑 得意 smirk' },
      { emoji: '😒', keywords: '不开心 无奈 unamused' },
      { emoji: '🙄', keywords: '翻白眼 eyeroll' },
      { emoji: '😬', keywords: '尴尬 咧嘴 grimace' },
      { emoji: '😌', keywords: '安心 放松 舒心 relieved' },
      { emoji: '😔', keywords: '失落 遗憾 pensive sad' },
      { emoji: '😴', keywords: '睡觉 困 休息 sleep tired' },
      { emoji: '😷', keywords: '口罩 生病 mask sick' },
      { emoji: '🤒', keywords: '发烧 生病 fever sick' },
      { emoji: '🤯', keywords: '震惊 头大 mind blown' },
      { emoji: '🥳', keywords: '庆祝 派对 恭喜 party celebrate' },
      { emoji: '😎', keywords: '墨镜 酷 自信 cool sunglasses' },
      { emoji: '🤓', keywords: '眼镜 专业 nerd study' },
      { emoji: '🧐', keywords: '观察 仔细 monocle inspect' },
      { emoji: '😕', keywords: '困惑 疑惑 confused' },
      { emoji: '😟', keywords: '担心 忧虑 worried' },
      { emoji: '😮', keywords: '惊讶 哇 surprised wow' },
      { emoji: '😲', keywords: '震惊 吃惊 astonished' },
      { emoji: '😳', keywords: '脸红 惊讶 flushed' },
      { emoji: '🥺', keywords: '恳求 可怜 拜托 pleading' },
      { emoji: '😢', keywords: '流泪 难过 抱歉 cry sad' },
      { emoji: '😭', keywords: '大哭 感动 抱歉 sob cry' },
      { emoji: '😱', keywords: '惊恐 吓到 scream shock' },
      { emoji: '😓', keywords: '汗 辛苦 抱歉 sweat' },
      { emoji: '😤', keywords: '傲娇 加油 triumph' },
      { emoji: '😡', keywords: '生气 愤怒 angry' },
    ],
  },
  {
    id: 'gestures',
    label: '手势礼仪',
    icon: '👍',
    items: [
      { emoji: '👍', keywords: '赞 好的 同意 没问题 thumbs up ok good yes' },
      { emoji: '👎', keywords: '踩 不行 否定 thumbs down no' },
      { emoji: '👌', keywords: 'ok 好的 没问题 完美 ok hand' },
      { emoji: '✌️', keywords: '胜利 耶 peace victory' },
      { emoji: '🤞', keywords: '许愿 祝好运 crossed fingers luck' },
      { emoji: '🤟', keywords: '爱你 手势 love you' },
      { emoji: '🤙', keywords: '打电话 联系 666 call me' },
      { emoji: '👋', keywords: '你好 再见 挥手 hello hi bye wave' },
      { emoji: '🤚', keywords: '举手 停 raised hand' },
      { emoji: '🖐️', keywords: '手掌 五 high five' },
      { emoji: '👏', keywords: '鼓掌 太棒了 祝贺 clap applause bravo' },
      { emoji: '🙌', keywords: '欢呼 太好了 庆祝 raised hands yay' },
      { emoji: '🫶', keywords: '比心 感谢 heart hands love' },
      { emoji: '👐', keywords: '摊手 开放 open hands' },
      { emoji: '🤲', keywords: '捧手 诚意 palms up' },
      { emoji: '🤝', keywords: '合作 成交 握手 达成协议 handshake deal agree' },
      { emoji: '🙏', keywords: '拜托 感谢 谢谢 辛苦了 please thanks pray' },
      { emoji: '✍️', keywords: '签字 写 确认 合同 write sign' },
      { emoji: '💪', keywords: '加油 力量 没问题 muscle strong power' },
      { emoji: '☝️', keywords: '第一 注意 提示 point up one' },
      { emoji: '👆', keywords: '看上面 指上 point up' },
      { emoji: '👇', keywords: '看下面 如下 详情 point down below' },
      { emoji: '👈', keywords: '左 point left' },
      { emoji: '👉', keywords: '右 这里 重点 point right' },
      { emoji: '👊', keywords: '加油 碰拳 fist bump' },
      { emoji: '✊', keywords: '坚持 握拳 fist' },
      { emoji: '🫡', keywords: '收到 明白 salute' },
      { emoji: '🙋', keywords: '我来 举手 raise hand' },
      { emoji: '🙇', keywords: '鞠躬 致歉 感谢 bow sorry thanks' },
    ],
  },
  {
    id: 'business',
    label: '外贸商务',
    icon: '📦',
    items: [
      { emoji: '📦', keywords: '包裹 纸箱 包装 发货 大货 box package carton ship' },
      { emoji: '🚚', keywords: '物流 货车 派送 运输 truck delivery logistics' },
      { emoji: '✈️', keywords: '空运 飞机 快递 国际 air freight flight express' },
      { emoji: '🚢', keywords: '海运 货轮 整柜 拼箱 ship sea freight container' },
      { emoji: '🏭', keywords: '工厂 生产 制造 源头 factory manufacture' },
      { emoji: '🏢', keywords: '公司 办公 总部 office company' },
      { emoji: '📄', keywords: '报价单 合同 发票 文件 pi quotation invoice document' },
      { emoji: '📑', keywords: '订单 明细 书签 资料 order tabs' },
      { emoji: '📋', keywords: '清单 装箱单 核对 clipboard packing list' },
      { emoji: '🧾', keywords: '账单 收据 发票 receipt invoice' },
      { emoji: '💰', keywords: '美金 货款 定金 尾款 money price payment deposit' },
      { emoji: '💵', keywords: '美元 现金 价格 dollar usd cash' },
      { emoji: '💳', keywords: '银行卡 刷卡 付款 card pay' },
      { emoji: '🏦', keywords: '银行 对公 汇款 T/T bank wire' },
      { emoji: '📈', keywords: '上涨 热销 增长 chart growth trend' },
      { emoji: '📊', keywords: '报表 数据 报价 bar chart data' },
      { emoji: '💼', keywords: '商务 合作 公文包 business briefcase' },
      { emoji: '📌', keywords: '重点 置顶 备注 pin note' },
      { emoji: '📍', keywords: '地址 港口 位置 定位 location port address' },
      { emoji: '🕒', keywords: '时间 交期 准时 排期 time schedule lead time' },
      { emoji: '⏳', keywords: '等待 生产中 处理中 hourglass waiting' },
      { emoji: '📅', keywords: '日期 交货期 排产 calendar date' },
      { emoji: '📞', keywords: '电话 联系 通话 phone call' },
      { emoji: '📱', keywords: '手机 WhatsApp 微信 mobile phone' },
      { emoji: '💻', keywords: '电脑 办公 邮箱 laptop computer' },
      { emoji: '📧', keywords: '邮件 邮箱 email mail' },
      { emoji: '🔍', keywords: '查找 检验 质检 search qc inspect' },
      { emoji: '✅', keywords: '完成 确认 现货 通过 check ok done ready' },
      { emoji: '☑️', keywords: '勾选 已核对 checkbox' },
      { emoji: '❌', keywords: '取消 错误 不可用 cross no cancel' },
      { emoji: '⚠️', keywords: '注意 提醒 警告 warning attention' },
      { emoji: '🔒', keywords: '安全 保密 锁单 lock safe' },
      { emoji: '🏷️', keywords: '标签 吊牌 价格牌 贴标 tag label price' },
      { emoji: '🛠️', keywords: '定制 维修 工艺 工具 custom oem tool' },
      { emoji: '⚙️', keywords: '规格 参数 生产 机器 gear spec' },
      { emoji: '🌐', keywords: '全球 外贸 出口 国际 global world trade' },
    ],
  },
  {
    id: 'hearts',
    label: '爱心庆贺',
    icon: '❤️',
    items: [
      { emoji: '❤️', keywords: '红心 爱心 喜欢 感谢 red heart love' },
      { emoji: '🧡', keywords: '橙心 温暖 orange heart' },
      { emoji: '💛', keywords: '黄心 友谊 yellow heart' },
      { emoji: '💚', keywords: '绿心 健康 WhatsApp green heart' },
      { emoji: '💙', keywords: '蓝心 信任 商务 blue heart' },
      { emoji: '💜', keywords: '紫心 purple heart' },
      { emoji: '🤍', keywords: '白心 纯洁 white heart' },
      { emoji: '💖', keywords: '闪亮爱心 喜爱 sparkling heart' },
      { emoji: '💗', keywords: '心动 growing heart' },
      { emoji: '💕', keywords: '双心 two hearts' },
      { emoji: '💯', keywords: '满分 100分 绝对 没问题 hundred perfect' },
      { emoji: '🔥', keywords: '火 爆款 热卖 畅销 fire hot bestseller' },
      { emoji: '✨', keywords: '闪亮 新品 亮点 推荐 sparkles new' },
      { emoji: '⭐', keywords: '星星 好评 收藏 推荐 star' },
      { emoji: '🌟', keywords: '闪耀 明星产品 glow star' },
      { emoji: '🎉', keywords: '庆祝 恭喜 成交 开张 party tada celebrate' },
      { emoji: '🎊', keywords: '彩带 庆贺 礼花 confetti' },
      { emoji: '🎁', keywords: '礼物 赠品 样品 gift sample' },
      { emoji: '🏆', keywords: '冠军 最佳 品质第一 trophy winner best' },
      { emoji: '🥇', keywords: '第一 金牌 品质 gold first' },
      { emoji: '🚀', keywords: '火箭 快速 发货 起飞 rocket fast launch' },
      { emoji: '⚡', keywords: '闪电 极速 现货 zap fast' },
      { emoji: '💎', keywords: '钻石 高端 精品 品质 diamond premium' },
      { emoji: '👑', keywords: '皇冠 VIP 尊贵 crown vip' },
      { emoji: '💥', keywords: '爆炸 特惠 促销 boom deal' },
      { emoji: '🔔', keywords: '铃铛 通知 提醒 bell notify' },
      { emoji: '📣', keywords: '公告 通知 促销 megaphone announce' },
    ],
  },
  {
    id: 'animals',
    label: '动物自然',
    icon: '🌿',
    items: [
      { emoji: '☀️', keywords: '太阳 晴天 早安 sun sunny morning' },
      { emoji: '🌤️', keywords: '多云 晴朗 cloud sun' },
      { emoji: '🌙', keywords: '月亮 晚安 夜晚 moon night' },
      { emoji: '🌈', keywords: '彩虹 美好 rainbow' },
      { emoji: '🌸', keywords: '樱花 花朵 春天 flower blossom' },
      { emoji: '🌹', keywords: '玫瑰 感谢 rose flower' },
      { emoji: '🌻', keywords: '向日葵 阳光 sunflower' },
      { emoji: '🌿', keywords: '绿叶 环保 天然 天然材质 leaf eco green' },
      { emoji: '🍀', keywords: '四叶草 幸运 clover lucky' },
      { emoji: '🌱', keywords: '发芽 培育 成长 sprout' },
      { emoji: '🌊', keywords: '海浪 出海 海洋 wave ocean' },
      { emoji: '🐶', keywords: '小狗 可爱 dog' },
      { emoji: '🐱', keywords: '小猫 可爱 cat' },
      { emoji: '🐼', keywords: '熊猫 中国 国宝 panda' },
      { emoji: '🦁', keywords: '狮子 强大 lion' },
      { emoji: '🐝', keywords: '蜜蜂 勤劳 bee' },
      { emoji: '🦋', keywords: '蝴蝶 butterfly' },
      { emoji: '🐬', keywords: '海豚 dolphin' },
      { emoji: '🐳', keywords: '鲸鱼 whale' },
      { emoji: '🦅', keywords: '老鹰 eagle' },
    ],
  },
  {
    id: 'food',
    label: '餐饮生活',
    icon: '☕',
    items: [
      { emoji: '☕', keywords: '咖啡 早安 下午茶 coffee tea morning' },
      { emoji: '🍵', keywords: '绿茶 喝茶 tea' },
      { emoji: '🥤', keywords: '饮料 奶茶 drink' },
      { emoji: '🍺', keywords: '啤酒 干杯 beer' },
      { emoji: '🥂', keywords: '干杯 庆祝 合作愉快 cheers celebrate' },
      { emoji: '🍾', keywords: '香槟 庆功 champagne' },
      { emoji: '🍎', keywords: '苹果 水果 apple' },
      { emoji: '🍊', keywords: '橘子 大吉大利 orange' },
      { emoji: '🍉', keywords: '西瓜 watermelon' },
      { emoji: '🍓', keywords: '草莓 strawberry' },
      { emoji: '🍰', keywords: '蛋糕 生日 甜品 cake birthday' },
      { emoji: '🎂', keywords: '生日蛋糕 birthday' },
      { emoji: '🍕', keywords: '披萨 pizza' },
      { emoji: '🍔', keywords: '汉堡 burger' },
      { emoji: '🍜', keywords: '面条 午饭 noodles' },
      { emoji: '🍱', keywords: '便当 午餐 bento' },
      { emoji: '✈️', keywords: '旅行 出差 travel' },
      { emoji: '🏠', keywords: '家 仓库 home' },
      { emoji: '🚗', keywords: '汽车 出行 car' },
      { emoji: '🛍️', keywords: '购物 零售 袋子 shopping bag' },
      { emoji: '👕', keywords: '服装 T恤 衣服 shirt apparel' },
      { emoji: '👟', keywords: '鞋子 运动鞋 shoes' },
      { emoji: '🎒', keywords: '书包 箱包 背包 bag' },
      { emoji: '⌚', keywords: '手表 智能表 watch' },
    ],
  },
];

export const ALL_EMOJI_ENTRIES: EmojiEntry[] = EMOJI_CATEGORIES.filter((c) => c.id !== 'recent').flatMap(
  (c) => c.items
);

export function getRecentEmojis(): string[] {
  if (typeof window === 'undefined') return DEFAULT_RECENT_EMOJIS;
  try {
    const raw = window.localStorage.getItem(RECENT_STORAGE_KEY);
    if (!raw) return DEFAULT_RECENT_EMOJIS;
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed) || parsed.length === 0) return DEFAULT_RECENT_EMOJIS;
    return parsed.filter((item): item is string => typeof item === 'string' && item.trim() !== '').slice(0, MAX_RECENT_EMOJIS);
  } catch {
    return DEFAULT_RECENT_EMOJIS;
  }
}

export function recordRecentEmoji(emoji: string): string[] {
  const clean = emoji.trim();
  if (!clean) return getRecentEmojis();
  const prev = getRecentEmojis();
  const next = [clean, ...prev.filter((item) => item !== clean)].slice(0, MAX_RECENT_EMOJIS);
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(RECENT_STORAGE_KEY, JSON.stringify(next));
    } catch {
      // ignore localStorage quota errors
    }
  }
  return next;
}

const segmenterRef: { instance: any | null } = { instance: null };

function splitGraphemes(text: string): string[] {
  if (!segmenterRef.instance && typeof Intl !== 'undefined' && typeof (Intl as any).Segmenter === 'function') {
    segmenterRef.instance = new (Intl as any).Segmenter(undefined, { granularity: 'grapheme' });
  }
  if (segmenterRef.instance) {
    return Array.from(segmenterRef.instance.segment(text), (s: any) => String(s.segment));
  }
  // Fallback grapheme-like matcher for older runtimes
  return (
    text.match(
      /(?:\p{RI}\p{RI}|\p{Extended_Pictographic}(?:\u200D\p{Extended_Pictographic}|\uFE0F|\p{Emoji_Modifier})*|\s+|.)/gu
    ) || []
  );
}

/**
 * Returns 1 | 2 | 3 when text consists purely of 1..3 standalone Emoji graphemes
 * (matching WhatsApp's jumbo emoji rendering), or 0 otherwise.
 */
export function getJumboEmojiCount(text: string): 0 | 1 | 2 | 3 {
  const trimmed = (text || '').trim();
  if (!trimmed || trimmed.length > 48) return 0;
  const graphemes = splitGraphemes(trimmed).filter((seg) => !/^\s+$/u.test(seg));
  if (graphemes.length < 1 || graphemes.length > 3) return 0;
  for (const seg of graphemes) {
    if (!/\p{Extended_Pictographic}/u.test(seg) || /[a-zA-Z0-9]/.test(seg)) {
      return 0;
    }
  }
  return graphemes.length as 1 | 2 | 3;
}

/**
 * Returns true when text contains at least one letter character worth translating.
 */
export function hasTranslatableLetters(text: string): boolean {
  return /\p{L}/u.test(text || '');
}
