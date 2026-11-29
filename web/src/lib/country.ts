// Concise Chinese country/region names tailored for B2B foreign trade teams,
// with browser Intl.DisplayNames(['zh-CN']) fallback covering all ISO-3166-1 codes.
const TRADE_COUNTRY_OVERRIDES: Record<string, string> = {
  CN: '中国',
  HK: '中国香港',
  MO: '中国澳门',
  TW: '中国台湾',
  US: '美国',
  CA: '加拿大',
  MX: '墨西哥',
  BR: '巴西',
  AR: '阿根廷',
  CL: '智利',
  CO: '哥伦比亚',
  PE: '秘鲁',
  VE: '委内瑞拉',
  EC: '厄瓜多尔',
  UY: '乌拉圭',
  PY: '巴拉圭',
  BO: '玻利维亚',
  PA: '巴拿马',
  CR: '哥斯达黎加',
  GT: '危地马拉',
  GB: '英国',
  DE: '德国',
  FR: '法国',
  IT: '意大利',
  ES: '西班牙',
  PT: '葡萄牙',
  NL: '荷兰',
  BE: '比利时',
  CH: '瑞士',
  AT: '奥地利',
  SE: '瑞典',
  NO: '挪威',
  DK: '丹麦',
  FI: '芬兰',
  PL: '波兰',
  CZ: '捷克',
  HU: '匈牙利',
  RO: '罗马尼亚',
  GR: '希腊',
  IE: '爱尔兰',
  UA: '乌克兰',
  BY: '白俄罗斯',
  RU: '俄罗斯',
  TR: '土耳其',
  AE: '阿联酋',
  SA: '沙特',
  IL: '以色列',
  QA: '卡塔尔',
  KW: '科威特',
  OM: '阿曼',
  BH: '巴林',
  JO: '约旦',
  LB: '黎巴嫩',
  IQ: '伊拉克',
  IR: '伊朗',
  EG: '埃及',
  ZA: '南非',
  NG: '尼日利亚',
  KE: '肯尼亚',
  TZ: '坦桑尼亚',
  UG: '乌干达',
  GH: '加纳',
  ET: '埃塞俄比亚',
  MA: '摩洛哥',
  DZ: '阿尔及利亚',
  TN: '突尼斯',
  SN: '塞内加尔',
  CI: '科特迪瓦',
  CM: '喀麦隆',
  JP: '日本',
  KR: '韩国',
  SG: '新加坡',
  MY: '马来西亚',
  TH: '泰国',
  VN: '越南',
  ID: '印尼',
  PH: '菲律宾',
  KH: '柬埔寨',
  LA: '老挝',
  MM: '缅甸',
  BN: '文莱',
  IN: '印度',
  PK: '巴基斯坦',
  BD: '孟加拉国',
  LK: '斯里兰卡',
  NP: '尼泊尔',
  KZ: '哈萨克斯坦',
  UZ: '乌兹别克斯坦',
  KG: '吉尔吉斯斯坦',
  AU: '澳大利亚',
  NZ: '新西兰',
};

let regionDisplayNames: Intl.DisplayNames | null = null;
try {
  regionDisplayNames = new Intl.DisplayNames(['zh-CN'], { type: 'region' });
} catch {
  regionDisplayNames = null;
}

export function formatCountryNameZh(countryCode?: string): string {
  if (!countryCode) return '';
  const code = countryCode.trim().toUpperCase();
  if (!code) return '';
  if (code === 'LID/未知') return '匿名标识';
  if (TRADE_COUNTRY_OVERRIDES[code]) {
    return TRADE_COUNTRY_OVERRIDES[code];
  }
  if (/^[A-Z]{2}$/.test(code) && regionDisplayNames) {
    try {
      const name = regionDisplayNames.of(code);
      if (name && name !== code) return name;
    } catch {
      // fallback below
    }
  }
  return code;
}
