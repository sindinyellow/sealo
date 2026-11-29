import React, { useEffect, useState } from 'react';
import {
  Smartphone,
  Plus,
  Trash2,
  ShieldCheck,
  ShieldAlert,
  Globe,
  QrCode,
  RefreshCw,
  Building2,
  ArrowRight,
  Wifi,
  Settings2,
  Pencil,
  Check,
  Cloud,
  Copy,
  KeyRound,
} from 'lucide-react';
import {
  apiFetch,
  buildMediaURL,
  ChannelType,
  User,
  WAChannel,
} from '../lib/api';
import { useAppStore } from '../stores/appStore';
import { Badge, Modal, SelectField, StatCard, Switch } from './ui/Primitives';
import { toast } from './ui/Toast';

const DEFAULT_WABA_BASE_URL = 'https://graph.facebook.com/v21.0';

const ChannelAvatarTile: React.FC<{
  ch: WAChannel;
  isMain: boolean;
  channelType: ChannelType | string;
}> = ({ ch, isMain, channelType }) => {
  const [imgFailed, setImgFailed] = useState(false);
  const resolvedSrc = buildMediaURL(ch.avatar_url);
  const isWaba = channelType === 'waba_api';

  useEffect(() => {
    setImgFailed(false);
  }, [resolvedSrc]);

  if (resolvedSrc && resolvedSrc.trim() && !imgFailed) {
    return (
      <div className="relative shrink-0">
        <img
          src={resolvedSrc}
          alt={ch.name}
          onError={() => setImgFailed(true)}
          className="w-10 h-10 rounded-xl object-cover bg-[#E2E8F0] dark:bg-[#1E293B] shadow-sm ring-1 ring-black/[0.08] dark:ring-white/15 select-none"
        />
        <span
          className={`absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 rounded-full ring-2 ring-white dark:ring-[#121826] ${
            ch.status === 'online' ? 'bg-emerald-500' : 'bg-slate-300 dark:bg-slate-600'
          }`}
        />
      </div>
    );
  }

  return (
    <div
      className={`w-10 h-10 rounded-xl flex items-center justify-center shrink-0 ${
        isWaba
          ? 'bg-emerald-50 text-emerald-600 dark:bg-emerald-950/50 dark:text-emerald-400'
          : isMain
          ? 'bg-[#EFF6FF] text-[#2563EB] dark:bg-[#1E3A8A]/40 dark:text-[#60A5FA]'
          : 'bg-violet-50 text-violet-600 dark:bg-violet-950/50 dark:text-violet-400'
      }`}
    >
      {isWaba ? (
        <Cloud className="w-5 h-5" />
      ) : isMain ? (
        <Building2 className="w-5 h-5" />
      ) : (
        <Smartphone className="w-5 h-5" />
      )}
    </div>
  );
};

type NetRouteMode = 'direct' | 'proxy';
type ProxyInputMode = 'url' | 'fields';
type ProxyProtocol = 'socks5' | 'socks5h' | 'http' | 'https';

interface ProxyFields {
  protocol: ProxyProtocol;
  host: string;
  port: string;
  username: string;
  password: string;
}

const EMPTY_PROXY_FIELDS: ProxyFields = {
  protocol: 'socks5',
  host: '',
  port: '',
  username: '',
  password: '',
};

function parseProxyUrlToFields(raw: string): ProxyFields {
  const trimmed = raw.trim();
  if (!trimmed) return { ...EMPTY_PROXY_FIELDS };
  try {
    const u = new URL(trimmed);
    const protoRaw = u.protocol.replace(/:$/, '').toLowerCase();
    const protocol: ProxyProtocol =
      protoRaw === 'socks5h' || protoRaw === 'http' || protoRaw === 'https'
        ? protoRaw
        : 'socks5';
    const host = u.hostname.includes(':') ? `[${u.hostname}]` : u.hostname;
    return {
      protocol,
      host,
      port: u.port || '',
      username: u.username ? decodeURIComponent(u.username) : '',
      password: u.password ? decodeURIComponent(u.password) : '',
    };
  } catch {
    return { ...EMPTY_PROXY_FIELDS };
  }
}

function buildProxyUrlFromFields(f: ProxyFields): string {
  const host = f.host.trim();
  if (!host) return '';
  const port = f.port.trim();
  const user = f.username.trim();
  const pass = f.password;
  const auth =
    user || pass
      ? `${encodeURIComponent(user)}${pass ? `:${encodeURIComponent(pass)}` : ''}@`
      : '';
  return `${f.protocol}://${auth}${host}${port ? `:${port}` : ''}`;
}

function maskProxyPasswordInUrl(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return '';
  try {
    const u = new URL(trimmed);
    if (!u.password) return trimmed;
    const auth = u.username ? `${u.username}:••••••@` : ':••••••@';
    return `${u.protocol}//${auth}${u.host}`;
  } catch {
    return trimmed;
  }
}

function normalizeProxyKey(raw?: string): string {
  const trimmed = (raw || '').trim();
  if (!trimmed) return '';
  try {
    const u = new URL(trimmed);
    let proto = u.protocol.toLowerCase();
    if (proto === 'socks5h:') proto = 'socks5:';
    let user = '';
    if (u.username) {
      try {
        user = `${decodeURIComponent(u.username)}@`;
      } catch {
        user = `${u.username}@`;
      }
    }
    return `${proto}//${user}${u.host.toLowerCase()}`;
  } catch {
    return trimmed.toLowerCase();
  }
}

function isLoopbackProxy(raw?: string): boolean {
  const trimmed = (raw || '').trim();
  if (!trimmed) return false;
  try {
    const u = new URL(trimmed);
    const host = u.hostname.replace(/^\[|\]$/g, '').toLowerCase();
    return host === '127.0.0.1' || host === 'localhost' || host === '::1';
  } catch {
    return /(^|\/\/|@)(127\.0\.0\.1|localhost|\[::1\]|::1)(:|\/|$)/i.test(trimmed);
  }
}

function validateClientProxyUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) {
    return '当前已选择「独立代理隔离」模式，请填写代理地址或切换为「本机网络直连」';
  }
  let u: URL;
  try {
    u = new URL(trimmed);
  } catch {
    return '代理地址格式错误，请填写如 socks5://user:pass@ip:port 或 http://ip:port';
  }
  const scheme = u.protocol.replace(/:$/, '').toLowerCase();
  if (!['socks5', 'socks5h', 'http', 'https'].includes(scheme)) {
    return `仅支持 socks5://、socks5h:// 或 http(s):// 代理协议（当前为 ${scheme || '未知'}）`;
  }
  if (!u.hostname) {
    return '代理地址缺少 IP 或域名';
  }
  const portNum = Number(u.port);
  if (!u.port || !Number.isInteger(portNum) || portNum < 1 || portNum > 65535) {
    return '代理地址必须包含有效的 1-65535 端口号';
  }
  return null;
}

function makeVerifyToken(): string {
  const arr = new Uint8Array(6);
  if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
    crypto.getRandomValues(arr);
  } else {
    for (let i = 0; i < arr.length; i++) arr[i] = Math.floor(Math.random() * 256);
  }
  return (
    'sealo_verify_' +
    Array.from(arr)
      .map((b) => b.toString(16).padStart(2, '0'))
      .join('')
  );
}

export const ChannelsPanel: React.FC = () => {
  const { user, eventTick, latestQRMap, refreshMe, setActiveTab, enableSandboxSim } = useAppStore();
  const [channels, setChannels] = useState<WAChannel[]>([]);
  const [seats, setSeats] = useState<User[]>([]);

  const webhookCallbackUrl =
    typeof window !== 'undefined'
      ? `${window.location.origin}/api/v1/webhooks/whatsapp`
      : '/api/v1/webhooks/whatsapp';

  // 新增通道弹窗状态
  const [createOpen, setCreateOpen] = useState(false);
  const [name, setName] = useState('');
  const [channelType, setChannelType] = useState<ChannelType>('personal_qr');
  const [shareMode, setShareMode] = useState<'shared_main' | 'bound_private'>('shared_main');
  const [ownerUserId, setOwnerUserId] = useState<string>('');
  const [netMode, setNetMode] = useState<NetRouteMode>('direct');
  const [proxyInputMode, setProxyInputMode] = useState<ProxyInputMode>('url');
  const [proxyUrl, setProxyUrl] = useState('');
  const [proxyFields, setProxyFields] = useState<ProxyFields>({ ...EMPTY_PROXY_FIELDS });
  const [wabaPhoneNumberId, setWabaPhoneNumberId] = useState('');
  const [wabaBusinessId, setWabaBusinessId] = useState('');
  const [wabaAccessToken, setWabaAccessToken] = useState('');
  const [wabaVerifyToken, setWabaVerifyToken] = useState(() => makeVerifyToken());
  const [wabaAppSecret, setWabaAppSecret] = useState('');
  const [wabaBaseUrl, setWabaBaseUrl] = useState(DEFAULT_WABA_BASE_URL);
  const [wabaPhone, setWabaPhone] = useState('');
  const [submitting, setSubmitting] = useState(false);

  // 编辑通道 / 更换代理弹窗状态
  const [editingChannel, setEditingChannel] = useState<WAChannel | null>(null);
  const [editName, setEditName] = useState('');
  const [editChannelType, setEditChannelType] = useState<ChannelType>('personal_qr');
  const [editShareMode, setEditShareMode] = useState<'shared_main' | 'bound_private'>('shared_main');
  const [editOwnerUserId, setEditOwnerUserId] = useState<string>('');
  const [editNetMode, setEditNetMode] = useState<NetRouteMode>('direct');
  const [editProxyInputMode, setEditProxyInputMode] = useState<ProxyInputMode>('url');
  const [editProxyUrl, setEditProxyUrl] = useState('');
  const [editProxyFields, setEditProxyFields] = useState<ProxyFields>({ ...EMPTY_PROXY_FIELDS });
  const [editWabaPhoneNumberId, setEditWabaPhoneNumberId] = useState('');
  const [editWabaBusinessId, setEditWabaBusinessId] = useState('');
  const [editWabaAccessToken, setEditWabaAccessToken] = useState('');
  const [editWabaVerifyToken, setEditWabaVerifyToken] = useState('');
  const [editWabaAppSecret, setEditWabaAppSecret] = useState('');
  const [editWabaBaseUrl, setEditWabaBaseUrl] = useState(DEFAULT_WABA_BASE_URL);
  const [editWabaPhone, setEditWabaPhone] = useState('');
  const [routingEnabled, setRoutingEnabled] = useState(true);
  const [routingMemberIds, setRoutingMemberIds] = useState<number[]>([]);
  const [savingEdit, setSavingEdit] = useState(false);

  // 扫码关联弹窗状态
  const [pairingChannel, setPairingChannel] = useState<WAChannel | null>(null);
  const [qrImg, setQrImg] = useState('');
  const [connectingId, setConnectingId] = useState<number | null>(null);

  const openPairingModal = (ch: WAChannel, initialQr?: string) => {
    setPairingChannel(ch);
    setQrImg(initialQr || latestQRMap[ch.id] || '');
  };

  const copyToClipboard = (val: string, label: string) => {
    navigator.clipboard?.writeText(val);
    toast.success(`已复制${label}`);
  };

  const loadChannels = async () => {
    try {
      const res = await apiFetch<{ channels: WAChannel[] }>('/api/v1/channels');
      setChannels(res.channels);
      if (pairingChannel) {
        const updated = res.channels.find((c) => c.id === pairingChannel.id);
        if (updated) {
          if (updated.status === 'online') {
            setPairingChannel(null);
            toast.success(`通道「${updated.name}」关联成功，已上线同步`);
          } else {
            setPairingChannel(updated);
          }
        }
      }
    } catch (err: any) {
      toast.error(err.message);
    }
  };

  useEffect(() => {
    loadChannels();
    if (user?.role === 'admin') {
      apiFetch<{ users: User[] }>('/api/v1/users')
        .then((r) => setSeats(r.users))
        .catch(() => {});
    }
  }, [eventTick]);

  useEffect(() => {
    if (pairingChannel && latestQRMap[pairingChannel.id]) {
      setQrImg(latestQRMap[pairingChannel.id]);
    }
  }, [latestQRMap, pairingChannel]);

  const openCreateModal = () => {
    const hasExistingDirect = channels.some(
      (c) =>
        !c.proxy_url &&
        c.device_note !== 'SIMULATED' &&
        c.channel_type === 'personal_qr'
    );
    setNetMode(hasExistingDirect ? 'proxy' : 'direct');
    setProxyInputMode('url');
    setProxyUrl('');
    setProxyFields({ ...EMPTY_PROXY_FIELDS });
    setCreateOpen(true);
  };

  const openEditModal = async (ch: WAChannel) => {
    if (user?.role !== 'admin') return;
    setEditingChannel(ch);
    setEditName(ch.name);
    const normalizedType: ChannelType =
      ch.channel_type === 'waba_api' ? 'waba_api' : 'personal_qr';
    setEditChannelType(normalizedType);
    setEditShareMode(ch.share_mode === 'bound_private' ? 'bound_private' : 'shared_main');
    setEditOwnerUserId(ch.owner_user_id ? String(ch.owner_user_id) : '');
    const existingProxy = ch.proxy_url || '';
    setEditNetMode(existingProxy ? 'proxy' : 'direct');
    setEditProxyInputMode('url');
    setEditProxyUrl(existingProxy);
    setEditProxyFields(parseProxyUrlToFields(existingProxy));
    setEditWabaPhoneNumberId(ch.waba_phone_number_id || '');
    setEditWabaBusinessId(ch.waba_business_id || '');
    setEditWabaAccessToken('');
    setEditWabaVerifyToken(ch.waba_verify_token || makeVerifyToken());
    setEditWabaAppSecret('');
    setEditWabaBaseUrl(ch.waba_base_url || DEFAULT_WABA_BASE_URL);
    setEditWabaPhone(ch.phone || '');
    setRoutingEnabled(true);
    setRoutingMemberIds([]);

    try {
      const r = await apiFetch<{ enabled: boolean; member_user_ids: number[] }>(
        `/api/v1/channels/${ch.id}/routing`
      );
      setRoutingEnabled(r.enabled);
      setRoutingMemberIds(r.member_user_ids || []);
    } catch {
      // ignore if routing rule not created yet
    }
  };

  const toggleRoutingSeat = (seatId: number) => {
    setRoutingMemberIds((prev) =>
      prev.includes(seatId) ? prev.filter((id) => id !== seatId) : [...prev, seatId]
    );
  };

  const handleSaveEdit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingChannel) return;
    let finalProxyUrl = '';
    if (editNetMode === 'proxy') {
      finalProxyUrl =
        editProxyInputMode === 'fields'
          ? buildProxyUrlFromFields(editProxyFields)
          : editProxyUrl.trim();
      const proxyErr = validateClientProxyUrl(finalProxyUrl);
      if (proxyErr) {
        toast.error(proxyErr);
        return;
      }
    }
    setSavingEdit(true);
    try {
      const payload: Record<string, any> = {
        name: editName,
        channel_type: editChannelType,
        share_mode: editShareMode,
        owner_user_id:
          editShareMode === 'bound_private' && editOwnerUserId ? Number(editOwnerUserId) : 0,
        proxy_url: finalProxyUrl,
      };
      if (editChannelType === 'waba_api') {
        payload.phone = editWabaPhone.trim();
        payload.waba_phone_number_id = editWabaPhoneNumberId.trim();
        payload.waba_business_id = editWabaBusinessId.trim();
        payload.waba_verify_token = editWabaVerifyToken.trim();
        payload.waba_base_url = editWabaBaseUrl.trim() || DEFAULT_WABA_BASE_URL;
        if (editWabaAccessToken.trim()) {
          payload.waba_access_token = editWabaAccessToken.trim();
        }
        if (editWabaAppSecret.trim()) {
          payload.waba_app_secret = editWabaAppSecret.trim();
        }
      }

      const res = await apiFetch<{ channel: WAChannel; reconnected: boolean }>(
        `/api/v1/channels/${editingChannel.id}`,
        {
          method: 'PATCH',
          body: JSON.stringify(payload),
        }
      );

      if (editShareMode === 'shared_main') {
        await apiFetch(`/api/v1/channels/${editingChannel.id}/routing`, {
          method: 'PUT',
          body: JSON.stringify({
            enabled: routingEnabled,
            member_user_ids: routingMemberIds,
          }),
        });
      }

      setEditingChannel(null);
      if (res.reconnected) {
        toast.success('新代理探测通过，已无缝切换隧道并完成重连');
      } else {
        toast.success(
          editChannelType === 'waba_api'
            ? '官方 Cloud API 通道配置已保存'
            : '通道与网络隧道配置已保存'
        );
      }
      await loadChannels();
    } catch (err: any) {
      toast.error(err.message);
      await loadChannels();
    } finally {
      setSavingEdit(false);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    let finalProxyUrl = '';
    if (netMode === 'proxy') {
      finalProxyUrl =
        proxyInputMode === 'fields'
          ? buildProxyUrlFromFields(proxyFields)
          : proxyUrl.trim();
      const proxyErr = validateClientProxyUrl(finalProxyUrl);
      if (proxyErr) {
        toast.error(proxyErr);
        return;
      }
    }
    setSubmitting(true);
    try {
      await apiFetch<{ channel: WAChannel }>('/api/v1/channels', {
        method: 'POST',
        body: JSON.stringify({
          name,
          channel_type: channelType,
          share_mode: shareMode,
          owner_user_id:
            shareMode === 'bound_private' && ownerUserId ? Number(ownerUserId) : undefined,
          proxy_url: finalProxyUrl,
          phone: channelType === 'waba_api' ? wabaPhone.trim() : undefined,
          waba_phone_number_id: channelType === 'waba_api' ? wabaPhoneNumberId.trim() : undefined,
          waba_business_id: channelType === 'waba_api' ? wabaBusinessId.trim() : undefined,
          waba_access_token: channelType === 'waba_api' ? wabaAccessToken.trim() : undefined,
          waba_verify_token: channelType === 'waba_api' ? wabaVerifyToken.trim() : undefined,
          waba_app_secret: channelType === 'waba_api' ? wabaAppSecret.trim() : undefined,
          waba_base_url:
            channelType === 'waba_api'
              ? wabaBaseUrl.trim() || DEFAULT_WABA_BASE_URL
              : undefined,
        }),
      });
      const createdType = channelType;
      setName('');
      setChannelType('personal_qr');
      setNetMode('proxy');
      setProxyInputMode('url');
      setProxyUrl('');
      setProxyFields({ ...EMPTY_PROXY_FIELDS });
      setWabaPhoneNumberId('');
      setWabaBusinessId('');
      setWabaAccessToken('');
      setWabaVerifyToken(makeVerifyToken());
      setWabaAppSecret('');
      setWabaBaseUrl(DEFAULT_WABA_BASE_URL);
      setWabaPhone('');
      setCreateOpen(false);

      toast.success(
        createdType === 'waba_api'
          ? '官方 Cloud API 通道创建成功，可点击「验证 API」测试凭证连通性'
          : 'WhatsApp 扫码通道创建成功（无 24h 限制），可点击「扫码关联」配对手机'
      );
      await loadChannels();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const handleConnect = async (ch: WAChannel) => {
    setConnectingId(ch.id);
    try {
      const res = await apiFetch<{ status: string; qr_data: string; channel: WAChannel }>(
        `/api/v1/channels/${ch.id}/connect`,
        { method: 'POST' }
      );
      await loadChannels();
      if (ch.channel_type === 'waba_api') {
        toast.success(`官方 Cloud API 凭证验证通过，通道「${ch.name}」在线`);
      } else if (res.status === 'qr_wait') {
        openPairingModal(res.channel || ch, res.qr_data);
      } else if (res.status === 'online') {
        toast.success(`通道「${ch.name}」已恢复在线连接`);
      }
    } catch (err: any) {
      toast.error(err.message);
      await loadChannels();
    } finally {
      setConnectingId(null);
    }
  };

  const handleDelete = async (id: number) => {
    try {
      await apiFetch(`/api/v1/channels/${id}`, { method: 'DELETE' });
      toast.info('已移除该消息通道');
      await loadChannels();
      await refreshMe();
    } catch (err: any) {
      toast.error(err.message);
    }
  };

  const onlineCount = channels.filter(
    (c) => c.status === 'online' && c.circuit_state !== 'tripped'
  ).length;
  const proxyProtectedCount = channels.filter((c) => !!c.proxy_url).length;
  const activeSeats = seats.filter((s) => s.is_active);

  const renderNetworkRouteSection = (opts: {
    mode: NetRouteMode;
    setMode: (m: NetRouteMode) => void;
    inputMode: ProxyInputMode;
    setInputMode: (im: ProxyInputMode) => void;
    urlValue: string;
    setUrlValue: (v: string) => void;
    fieldsValue: ProxyFields;
    setFieldsValue: (f: ProxyFields) => void;
    excludeChannelId?: number;
    hintText: string;
  }) => {
    const otherDirectChannels = channels.filter(
      (c) =>
        !c.proxy_url &&
        c.device_note !== 'SIMULATED' &&
        c.channel_type === 'personal_qr' &&
        c.id !== opts.excludeChannelId
    );
    const otherDirectNames = otherDirectChannels.map((c) => c.name).join('、');

    const switchInputMode = (nextMode: ProxyInputMode) => {
      if (nextMode === opts.inputMode) return;
      if (nextMode === 'fields') {
        opts.setFieldsValue(parseProxyUrlToFields(opts.urlValue));
      } else {
        const built = buildProxyUrlFromFields(opts.fieldsValue);
        if (built) opts.setUrlValue(built);
      }
      opts.setInputMode(nextMode);
    };

    const previewUrl =
      opts.inputMode === 'fields'
        ? buildProxyUrlFromFields(opts.fieldsValue)
        : opts.urlValue.trim();
    const previewProxyKey = normalizeProxyKey(previewUrl);
    const sharedPreviewPeers =
      opts.mode === 'proxy' && previewProxyKey
        ? channels.filter(
            (c) =>
              c.device_note !== 'SIMULATED' &&
              c.id !== opts.excludeChannelId &&
              normalizeProxyKey(c.proxy_url) === previewProxyKey
          )
        : [];
    const previewIsLoopback = opts.mode === 'proxy' && isLoopbackProxy(previewUrl);

    return (
      <div className="space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
            网络出口模式
          </label>
          <span className="text-[11px] text-[#94A3B8]">
            单号可用本机直连 · 多号建议一号一 SOCKS5 隔离
          </span>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <button
            type="button"
            onClick={() => opts.setMode('direct')}
            className={`p-3 rounded-xl border text-left transition-all ${
              opts.mode === 'direct'
                ? 'border-[#2563EB] bg-[#EFF6FF]/75 dark:bg-[#1E3A8A]/30 ring-1 ring-[#2563EB]/20'
                : 'border-[#E2E8F0] dark:border-[#222B3C] hover:border-[#94A3B8]'
            }`}
          >
            <div className="text-xs font-semibold text-[#0F172A] dark:text-white flex items-center justify-between gap-1.5">
              <span className="inline-flex items-center gap-1.5">
                <Globe className="w-3.5 h-3.5 text-[#2563EB]" />
                <span>本机网络直连</span>
              </span>
              {opts.mode === 'direct' && <Check className="w-3.5 h-3.5 text-[#2563EB]" />}
            </div>
            <div className="text-[11.5px] text-[#64748B] mt-1 leading-relaxed">
              走当前服务器/本机原生 IP，适合海外服务器首个主号直接上线
            </div>
          </button>

          <button
            type="button"
            onClick={() => opts.setMode('proxy')}
            className={`p-3 rounded-xl border text-left transition-all ${
              opts.mode === 'proxy'
                ? 'border-[#2563EB] bg-[#EFF6FF]/75 dark:bg-[#1E3A8A]/30 ring-1 ring-[#2563EB]/20'
                : 'border-[#E2E8F0] dark:border-[#222B3C] hover:border-[#94A3B8]'
            }`}
          >
            <div className="text-xs font-semibold text-[#0F172A] dark:text-white flex items-center justify-between gap-1.5">
              <span className="inline-flex items-center gap-1.5">
                <ShieldCheck className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" />
                <span>独立代理隔离 (SOCKS5 / HTTP)</span>
              </span>
              {opts.mode === 'proxy' && <Check className="w-3.5 h-3.5 text-[#2563EB]" />}
            </div>
            <div className="text-[11.5px] text-[#64748B] mt-1 leading-relaxed">
              专属静态 IP 隔离，断线自动硬熔断，绝不回退宿主机原生 IP
            </div>
          </button>
        </div>

        {otherDirectChannels.length > 0 && opts.mode === 'direct' && (
          <div className="px-3 py-2 rounded-xl bg-amber-50/90 dark:bg-amber-950/35 border border-amber-200 dark:border-amber-800/70 flex items-start gap-2 text-[11.5px] text-amber-800 dark:text-amber-200 leading-relaxed">
            <ShieldAlert className="w-4 h-4 text-amber-600 dark:text-amber-400 shrink-0 mt-0.5" />
            <span>
              多号同 IP 风险提示：已有通道「{otherDirectNames}」占用本机网络直连。即使是海外独立服务器，多个账号共用同一出口 IP 也容易触发关联风控，建议为新账号配置独立 SOCKS5 代理。
            </span>
          </div>
        )}

        {otherDirectChannels.length > 0 && opts.mode === 'proxy' && (
          <div className="px-3 py-2 rounded-xl bg-[#EFF6FF]/70 dark:bg-[#1E3A8A]/25 border border-[#BFDBFE] dark:border-[#1E40AF]/60 text-[11.5px] text-[#1D4ED8] dark:text-[#93C5FD] leading-relaxed">
            已有直连通道（{otherDirectNames}），已自动为您切换至独立 SOCKS5 代理隔离模式以防止同 IP 关联。
          </div>
        )}

        {opts.mode === 'proxy' && (
          <div className="p-3.5 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] space-y-3">
            <div className="flex items-center justify-between gap-2 flex-wrap">
              <span className="text-xs font-semibold text-[#0F172A] dark:text-white">
                专属代理节点配置
              </span>
              <div className="inline-flex p-0.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#243047]">
                <button
                  type="button"
                  onClick={() => switchInputMode('url')}
                  className={`h-6 px-2.5 rounded-md text-[11px] font-medium transition-colors ${
                    opts.inputMode === 'url'
                      ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/45 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                      : 'text-[#64748B] hover:text-[#0F172A] dark:hover:text-white'
                  }`}
                >
                  粘贴连接串
                </button>
                <button
                  type="button"
                  onClick={() => switchInputMode('fields')}
                  className={`h-6 px-2.5 rounded-md text-[11px] font-medium transition-colors ${
                    opts.inputMode === 'fields'
                      ? 'bg-[#EFF6FF] dark:bg-[#1E3A8A]/45 text-[#2563EB] dark:text-[#60A5FA] font-semibold'
                      : 'text-[#64748B] hover:text-[#0F172A] dark:hover:text-white'
                  }`}
                >
                  分项填写
                </button>
              </div>
            </div>

            {opts.inputMode === 'url' ? (
              <div className="space-y-1.5">
                <input
                  type="text"
                  placeholder="socks5://user:pass@ip:port 或 socks5://127.0.0.1:10808"
                  value={opts.urlValue}
                  onChange={(e) => opts.setUrlValue(e.target.value)}
                  className="w-full ui-input font-mono text-xs bg-white dark:bg-[#121826]"
                />
              </div>
            ) : (
              <div className="space-y-2.5">
                <div className="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
                  <div className="sm:col-span-4 space-y-1">
                    <label className="block text-[11px] font-medium text-[#64748B]">
                      代理协议
                    </label>
                    <SelectField
                      compact
                      value={opts.fieldsValue.protocol}
                      onChange={(e) =>
                        opts.setFieldsValue({
                          ...opts.fieldsValue,
                          protocol: e.target.value as ProxyProtocol,
                        })
                      }
                    >
                      <option value="socks5">SOCKS5 (推荐)</option>
                      <option value="socks5h">SOCKS5H</option>
                      <option value="http">HTTP</option>
                      <option value="https">HTTPS</option>
                    </SelectField>
                  </div>
                  <div className="sm:col-span-5 space-y-1">
                    <label className="block text-[11px] font-medium text-[#64748B]">
                      代理 IP / 域名 *
                    </label>
                    <input
                      type="text"
                      placeholder="154.23.66.18"
                      value={opts.fieldsValue.host}
                      onChange={(e) =>
                        opts.setFieldsValue({ ...opts.fieldsValue, host: e.target.value })
                      }
                      className="w-full ui-input h-8 font-mono text-xs bg-white dark:bg-[#121826]"
                    />
                  </div>
                  <div className="sm:col-span-3 space-y-1">
                    <label className="block text-[11px] font-medium text-[#64748B]">
                      端口 *
                    </label>
                    <input
                      type="text"
                      inputMode="numeric"
                      placeholder="1080"
                      value={opts.fieldsValue.port}
                      onChange={(e) =>
                        opts.setFieldsValue({
                          ...opts.fieldsValue,
                          port: e.target.value.replace(/[^\d]/g, ''),
                        })
                      }
                      className="w-full ui-input h-8 font-mono text-xs bg-white dark:bg-[#121826]"
                    />
                  </div>
                </div>

                <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                  <div className="space-y-1">
                    <label className="block text-[11px] font-medium text-[#64748B]">
                      认证账号（无密码可留空）
                    </label>
                    <input
                      type="text"
                      placeholder="proxy_user"
                      value={opts.fieldsValue.username}
                      onChange={(e) =>
                        opts.setFieldsValue({ ...opts.fieldsValue, username: e.target.value })
                      }
                      className="w-full ui-input h-8 font-mono text-xs bg-white dark:bg-[#121826]"
                    />
                  </div>
                  <div className="space-y-1">
                    <label className="block text-[11px] font-medium text-[#64748B]">
                      认证密码（无密码可留空）
                    </label>
                    <input
                      type="password"
                      placeholder="••••••"
                      value={opts.fieldsValue.password}
                      onChange={(e) =>
                        opts.setFieldsValue({ ...opts.fieldsValue, password: e.target.value })
                      }
                      className="w-full ui-input h-8 font-mono text-xs bg-white dark:bg-[#121826]"
                    />
                  </div>
                </div>

                {previewUrl && (
                  <div className="px-2.5 py-1.5 rounded-lg bg-white dark:bg-[#121826] border border-[#E2E8F0] dark:border-[#243047] text-[11px] font-mono text-[#475569] dark:text-[#94A3B8] truncate">
                    拼接结果：{maskProxyPasswordInUrl(previewUrl)}
                  </div>
                )}
              </div>
            )}

            {sharedPreviewPeers.length > 0 && (
              <div className="p-2.5 rounded-lg bg-amber-50 dark:bg-amber-950/35 border border-amber-200 dark:border-amber-900/60 text-xs text-amber-800 dark:text-amber-300 flex items-start gap-2 leading-relaxed">
                <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5 text-amber-600 dark:text-amber-400" />
                <div>
                  <p className="font-semibold">
                    多号共用同一代理风险：与 {sharedPreviewPeers.map((c) => `「${c.name}」`).join('、')} 使用相同出口（{maskProxyPasswordInUrl(previewUrl)}）
                  </p>
                  <p className="mt-0.5 text-[11px] opacity-90">
                    多真实账号共用代理在扫码或陌生首触达时易被判定关联封号；仍可保存当前配置，但生产环境强烈建议一账号一独立住宅代理。
                    {previewIsLoopback &&
                      ' 检测到本地回环代理（127.0.0.1 / localhost），请确保各通道分流至不同远端出口节点。'}
                  </p>
                </div>
              </div>
            )}

            <p className="text-[11px] text-[#64748B] leading-relaxed">{opts.hintText}</p>
          </div>
        )}
      </div>
    );
  };

  const renderStatusBadge = (ch: WAChannel) => {
    if (ch.circuit_state === 'tripped') {
      return (
        <Badge variant="rose" dot>
          代理断线硬熔断
        </Badge>
      );
    }
    switch (ch.status) {
      case 'online': {
        const handle = ch.phone ? ` · ${ch.phone}` : '';
        return (
          <Badge variant="emerald" dot>
            在线同步{handle}
          </Badge>
        );
      }
      case 'kicked':
        return (
          <Badge variant="rose" dot>
            被手机端踢出
          </Badge>
        );
      case 'qr_wait':
        return (
          <Badge variant="amber" dot>
            等待扫码关联
          </Badge>
        );
      default:
        return (
          <Badge variant="neutral" dot>
            未连接离线
          </Badge>
        );
    }
  };

  return (
    <div className="flex-1 flex flex-col h-full overflow-hidden bg-[#F8FAFC] dark:bg-[#0D121D]">
      {/* 顶栏 */}
      <div className="h-[60px] px-7 border-b border-[#E2E8F0] dark:border-[#222B3C] bg-white dark:bg-[#121826] flex items-center justify-between gap-4 shrink-0">
        <div className="flex items-center gap-3">
          <h1 className="text-[16px] font-semibold text-[#0F172A] dark:text-white">
            消息通道与网络隧道
          </h1>
          <Badge variant="neutral">已接入 {channels.length} 个通道 · 不限数量</Badge>
        </div>

        {user?.role === 'admin' && (
          <button
            type="button"
            onClick={openCreateModal}
            className="ui-btn-primary h-9 px-4 text-xs"
          >
            <Plus className="w-4 h-4" />
            <span>新增消息通道</span>
          </button>
        )}
      </div>

      <div className="flex-1 overflow-y-auto px-7 py-6">
        <div className="max-w-6xl mx-auto space-y-6">
          {/* 3 卡运行遥测 */}
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <StatCard
              label="已登记通道实例"
              value={channels.length}
              hint="WhatsApp 扫码与官方 Cloud API 统一接管"
              tone="blue"
              icon={<Smartphone className="w-4 h-4" />}
            />
            <StatCard
              label="实时在线同步"
              value={onlineCount}
              hint="独立单写队列拟人节流发信中"
              tone="emerald"
              icon={<Wifi className="w-4 h-4" />}
            />
            <StatCard
              label="已绑定固定住宅代理"
              value={proxyProtectedCount}
              hint="断连自动硬熔断，零原生 IP 暴露"
              tone="amber"
              icon={<ShieldCheck className="w-4 h-4" />}
            />
          </div>

          {/* 通道拓扑卡片矩阵 */}
          {channels.length > 0 ? (
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-4">
              {channels.map((ch) => {
                const isMain = ch.share_mode === 'shared_main';
                const isWaba = ch.channel_type === 'waba_api';
                const tripped = ch.circuit_state === 'tripped';
                const isAdmin = user?.role === 'admin';
                const isSimulated = ch.device_note === 'SIMULATED';
                const chProxyKey = normalizeProxyKey(ch.proxy_url);
                const sharedProxyPeers =
                  !isSimulated && chProxyKey
                    ? channels.filter(
                        (other) =>
                          other.id !== ch.id &&
                          other.device_note !== 'SIMULATED' &&
                          normalizeProxyKey(other.proxy_url) === chProxyKey
                      )
                    : [];
                const chLoopbackProxy = !isSimulated && isLoopbackProxy(ch.proxy_url);
                const sharedDirectPeers =
                  !isSimulated &&
                  ch.channel_type === 'personal_qr' &&
                  !(ch.proxy_url || '').trim()
                    ? channels.filter(
                        (other) =>
                          other.id !== ch.id &&
                          other.device_note !== 'SIMULATED' &&
                          other.channel_type === ch.channel_type &&
                          !(other.proxy_url || '').trim()
                      )
                    : [];
                return (
                  <div
                    key={ch.id}
                    className={`ui-card-hover p-5 flex flex-col justify-between gap-4 ${
                      tripped || ch.status === 'kicked'
                        ? 'border-rose-300 dark:border-rose-900/70'
                        : ''
                    }`}
                  >
                    <div className="flex items-start justify-between gap-3">
                      <div className="flex items-start gap-3.5 min-w-0">
                        <ChannelAvatarTile ch={ch} isMain={isMain} channelType={ch.channel_type} />

                        <div className="min-w-0 space-y-1.5">
                          <div className="flex items-center gap-2 flex-wrap">
                            <span className="text-[15px] font-semibold text-[#0F172A] dark:text-white">
                              {ch.name}
                            </span>
                            <Badge variant={isMain ? 'blue' : 'violet'}>
                              {isMain ? '团队公共主号' : '员工绑定私号'}
                            </Badge>
                            {isWaba ? (
                              <Badge variant="emerald">官方 Cloud API · 24h 窗口</Badge>
                            ) : (
                              <Badge variant="neutral">WA 扫码直连 · 无 24h 限制</Badge>
                            )}
                            {ch.device_note === 'SIMULATED' && (
                              <Badge variant="neutral">沙盘仿真号</Badge>
                            )}
                            {sharedProxyPeers.length > 0 && (
                              <Badge variant="amber">同代理关联风险</Badge>
                            )}
                            {sharedDirectPeers.length > 0 && (
                              <Badge variant="amber">多号直连同 IP 风险</Badge>
                            )}
                          </div>
                          <div className="flex items-center gap-2 flex-wrap">
                            {renderStatusBadge(ch)}
                            {isWaba && ch.waba_phone_number_id && (
                              <span className="text-xs font-mono text-[#64748B]">
                                Phone ID: {ch.waba_phone_number_id}
                              </span>
                            )}
                          </div>
                        </div>
                      </div>

                      {isAdmin && (
                        <div className="flex items-center gap-1.5 shrink-0">
                          <button
                            type="button"
                            onClick={() => openEditModal(ch)}
                            className="ui-btn-secondary h-8 px-2.5 text-xs"
                            title="编辑代理与通道设置"
                          >
                            <Settings2 className="w-3.5 h-3.5 text-[#64748B] dark:text-[#94A3B8]" />
                            <span>编辑</span>
                          </button>
                          <button
                            type="button"
                            onClick={() => handleConnect(ch)}
                            disabled={connectingId === ch.id}
                            className="ui-btn-secondary h-8 px-3 text-xs"
                          >
                            {isWaba ? (
                              <>
                                <KeyRound className="w-3.5 h-3.5 text-emerald-600" />
                                <span>{connectingId === ch.id ? '验证中...' : '验证 API'}</span>
                              </>
                            ) : ch.status === 'online' ? (
                              <>
                                <RefreshCw className="w-3.5 h-3.5" /> 重连
                              </>
                            ) : (
                              <>
                                <QrCode className="w-3.5 h-3.5 text-[#2563EB]" />
                                <span>{connectingId === ch.id ? '检测中...' : '扫码关联'}</span>
                              </>
                            )}
                          </button>
                          <button
                            type="button"
                            onClick={() => handleDelete(ch.id)}
                            className="h-8 w-8 rounded-lg flex items-center justify-center text-[#94A3B8] hover:text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 transition-colors"
                            title="移除通道"
                          >
                            <Trash2 className="w-4 h-4" />
                          </button>
                        </div>
                      )}
                    </div>

                    {/* 可视化网络隧道拓扑条（点击胶囊可直接更换代理） */}
                    <div className="p-3 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] flex items-center justify-between gap-2 text-xs">
                      <span className="font-medium text-[#334155] dark:text-[#CBD5E1] whitespace-nowrap">
                        Sealo 实例
                      </span>
                      <ArrowRight className="w-3.5 h-3.5 text-[#94A3B8] shrink-0" />
                      <button
                        type="button"
                        disabled={!isAdmin}
                        onClick={() => openEditModal(ch)}
                        title={isAdmin ? '点击更换或配置专属代理' : undefined}
                        className={`group px-2.5 py-1 rounded-md font-mono text-[11.5px] truncate max-w-[260px] flex items-center gap-1.5 transition-all ${
                          isAdmin
                            ? 'cursor-pointer hover:ring-2 hover:ring-[#2563EB]/35'
                            : 'cursor-default'
                        } ${
                          tripped
                            ? 'bg-rose-100 text-rose-700 dark:bg-rose-950/60 dark:text-rose-300'
                            : ch.proxy_url
                            ? 'bg-[#EFF6FF] text-[#1D4ED8] dark:bg-[#1E3A8A]/40 dark:text-[#93C5FD]'
                            : 'bg-[#E2E8F0]/70 text-[#475569] dark:bg-[#1E293B] dark:text-[#94A3B8]'
                        }`}
                      >
                        <Globe className="w-3 h-3 shrink-0" />
                        <span className="truncate">{ch.proxy_url || '本机网络直连'}</span>
                        {isAdmin && (
                          <Pencil className="w-2.5 h-2.5 shrink-0 opacity-50 group-hover:opacity-100 transition-opacity" />
                        )}
                      </button>
                      <ArrowRight className="w-3.5 h-3.5 text-[#94A3B8] shrink-0" />
                      <span className="font-medium text-[#334155] dark:text-[#CBD5E1] whitespace-nowrap">
                        {isWaba ? 'Meta Cloud API' : 'WhatsApp'}
                      </span>
                    </div>

                    {sharedProxyPeers.length > 0 && (
                      <div className="p-2.5 rounded-lg bg-amber-50 dark:bg-amber-950/35 border border-amber-200 dark:border-amber-900/60 text-xs text-amber-800 dark:text-amber-300 flex items-start gap-2 leading-relaxed">
                        <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5 text-amber-600 dark:text-amber-400" />
                        <div>
                          <span className="font-semibold">
                            检测到与 {sharedProxyPeers.map((p) => `「${p.name}」`).join('、')} 共用相同代理出口，多号同 IP 存在关联风控隐患；建议为每个账号配置独立住宅代理。
                          </span>
                          {chLoopbackProxy && (
                            <p className="mt-0.5 text-[11px] opacity-90">
                              注意：当前使用本机回环代理（127.0.0.1 / localhost），若代理客户端未按端口或入站规则分流，多账号实际上会共用同一公网出口 IP。
                            </p>
                          )}
                        </div>
                      </div>
                    )}

                    {tripped && ch.circuit_reason && (
                      <div className="text-xs text-rose-600 dark:text-rose-400 font-medium">
                        熔断保护原因：{ch.circuit_reason}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          ) : (
            <div className="ui-card p-14 text-center space-y-4">
              <div className="w-12 h-12 rounded-2xl bg-[#EFF6FF] dark:bg-[#1E3A8A]/35 text-[#2563EB] dark:text-[#60A5FA] flex items-center justify-center mx-auto">
                <Smartphone className="w-6 h-6" />
              </div>
              <div className="space-y-1 max-w-md mx-auto">
                <h3 className="text-[15px] font-semibold text-[#0F172A] dark:text-white">
                  尚未接入消息通道
                </h3>
                <p className="text-xs text-[#64748B] leading-relaxed">
                  {enableSandboxSim
                    ? '支持接入 WhatsApp 扫码号与 Meta 官方 Cloud API；也可前往「风控盾与演练台」一键生成仿真通道体验完整流程。'
                    : '支持接入 WhatsApp 手机扫码号（无 24h 限制）与 Meta 官方 Cloud API。'}
                </p>
              </div>
              <div className="flex items-center justify-center gap-3">
                {user?.role === 'admin' && (
                  <>
                    <button
                      type="button"
                      onClick={openCreateModal}
                      className="ui-btn-primary"
                    >
                      <Plus className="w-4 h-4" />
                      <span>新增消息通道</span>
                    </button>
                    {enableSandboxSim && (
                      <button
                        type="button"
                        onClick={() => setActiveTab('alerts')}
                        className="ui-btn-secondary"
                      >
                        前往沙盘生成模拟通道
                      </button>
                    )}
                  </>
                )}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* 编辑通道与更换代理弹窗 */}
      <Modal
        open={!!editingChannel}
        onClose={() => !savingEdit && setEditingChannel(null)}
        title={`编辑通道与配置：${editingChannel?.name || ''}`}
        subtitle="支持 WhatsApp（扫码 / Cloud API）接入方式与代理隧道配置"
        maxWidth="max-w-lg"
      >
        <form onSubmit={handleSaveEdit} className="space-y-4 max-h-[76vh] overflow-y-auto pr-1">
          {editingChannel?.phone && (
            <div className="px-3.5 py-2.5 rounded-xl bg-emerald-50/80 dark:bg-emerald-950/30 border border-emerald-200/80 dark:border-emerald-900/60 flex items-center justify-between gap-2 text-xs text-emerald-800 dark:text-emerald-300">
              <span>已绑定号码：{editingChannel.phone}</span>
              <span className="font-medium">
                {editChannelType === 'waba_api' ? 'WA Cloud API 接入' : '更换代理无需重新登录'}
              </span>
            </div>
          )}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                通道识别名称
              </label>
              <input
                type="text"
                required
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
                className="w-full ui-input"
              />
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                接入协议类型
              </label>
              <SelectField
                value={editChannelType}
                onChange={(e) => setEditChannelType(e.target.value as ChannelType)}
              >
                <option value="personal_qr">📱 WhatsApp 手机扫码（无 24h 限制）</option>
                <option value="waba_api">☁️ WhatsApp 官方 Cloud API</option>
              </SelectField>
            </div>
          </div>

          {editChannelType === 'waba_api' && (
            <div className="p-3.5 rounded-xl bg-emerald-50/55 dark:bg-emerald-950/20 border border-emerald-200/80 dark:border-emerald-900/60 space-y-3">
              <div className="text-xs font-semibold text-emerald-800 dark:text-emerald-300 flex items-center gap-1.5">
                <Cloud className="w-3.5 h-3.5" />
                <span>Meta WhatsApp Cloud API 凭证与 Webhook</span>
              </div>

              <div className="space-y-1">
                <label className="block text-xs font-medium text-[#475569] dark:text-[#94A3B8]">
                  Meta Webhook 回调地址 (Callback URL)
                </label>
                <div className="flex items-center gap-1.5">
                  <input
                    type="text"
                    readOnly
                    value={webhookCallbackUrl}
                    className="flex-1 ui-input font-mono text-xs bg-white/80 dark:bg-[#0D121D]"
                  />
                  <button
                    type="button"
                    onClick={() => copyToClipboard(webhookCallbackUrl, 'Webhook 回调地址')}
                    className="ui-btn-secondary h-9 px-2.5 text-xs shrink-0"
                  >
                    <Copy className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    Phone Number ID *
                  </label>
                  <input
                    type="text"
                    required
                    placeholder="例如：398120495812345"
                    value={editWabaPhoneNumberId}
                    onChange={(e) => setEditWabaPhoneNumberId(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    WABA Business ID
                  </label>
                  <input
                    type="text"
                    placeholder="选填：企业 WhatsApp 账户 ID"
                    value={editWabaBusinessId}
                    onChange={(e) => setEditWabaBusinessId(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                  Permanent Access Token
                </label>
                <input
                  type="password"
                  placeholder={
                    editingChannel?.waba_token_preview
                      ? `已配置 (${editingChannel.waba_token_preview})，留空保持不变`
                      : '粘贴 Meta 系统用户永久令牌 EAAG...'
                  }
                  value={editWabaAccessToken}
                  onChange={(e) => setEditWabaAccessToken(e.target.value)}
                  className="w-full ui-input font-mono text-xs"
                />
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    Webhook Verify Token
                  </label>
                  <div className="flex items-center gap-1">
                    <input
                      type="text"
                      value={editWabaVerifyToken}
                      onChange={(e) => setEditWabaVerifyToken(e.target.value)}
                      className="flex-1 ui-input font-mono text-xs"
                    />
                    <button
                      type="button"
                      onClick={() => copyToClipboard(editWabaVerifyToken, 'Verify Token')}
                      className="ui-btn-secondary h-9 px-2 text-xs shrink-0"
                      title="复制 Verify Token"
                    >
                      <Copy className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    App Secret（Webhook 验签，选填）
                  </label>
                  <input
                    type="password"
                    placeholder={
                      editingChannel?.has_waba_app_secret
                        ? '已配置（留空保持不变）'
                        : 'Meta 应用 App Secret'
                    }
                    value={editWabaAppSecret}
                    onChange={(e) => setEditWabaAppSecret(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    显示号码 (选填)
                  </label>
                  <input
                    type="text"
                    placeholder="+1 415 555 0100"
                    value={editWabaPhone}
                    onChange={(e) => setEditWabaPhone(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    Graph API Base URL
                  </label>
                  <input
                    type="text"
                    value={editWabaBaseUrl}
                    onChange={(e) => setEditWabaBaseUrl(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
              </div>
            </div>
          )}

          {renderNetworkRouteSection({
            mode: editNetMode,
            setMode: setEditNetMode,
            inputMode: editProxyInputMode,
            setInputMode: setEditProxyInputMode,
            urlValue: editProxyUrl,
            setUrlValue: setEditProxyUrl,
            fieldsValue: editProxyFields,
            setFieldsValue: setEditProxyFields,
            excludeChannelId: editingChannel?.id,
            hintText:
              '保存时将先探测新代理节点连通性：探测通过后自动平滑切换隧道并重连；若新代理不可达将拦截报错并保持原连接不断开。',
          })}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                协同运营模式
              </label>
              <SelectField
                value={editShareMode}
                onChange={(e) => setEditShareMode(e.target.value as any)}
              >
                <option value="shared_main">团队公共主号（轮询派单）</option>
                <option value="bound_private">员工绑定跟进号（个人私号）</option>
              </SelectField>
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                私号归属坐席
              </label>
              <SelectField
                disabled={editShareMode !== 'bound_private'}
                value={editOwnerUserId}
                onChange={(e) => setEditOwnerUserId(e.target.value)}
              >
                <option value="">
                  {editShareMode === 'bound_private' ? '请选择归属坐席' : '公共主号全员共享'}
                </option>
                {seats.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.display_name} ({s.username})
                  </option>
                ))}
              </SelectField>
            </div>
          </div>

          {editShareMode === 'shared_main' && (
            <div className="p-3.5 rounded-xl bg-[#F8FAFC] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#222B3C] space-y-3">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <div className="text-[13px] font-medium text-[#0F172A] dark:text-white">
                    新客进线自动轮询派单 (Round-Robin)
                  </div>
                  <div className="text-[11.5px] text-[#64748B]">
                    老客自动回归原归属人；全新陌生询盘按勾选坐席依次公平分配
                  </div>
                </div>
                <Switch checked={routingEnabled} onChange={setRoutingEnabled} />
              </div>

              {routingEnabled && (
                <div className="flex flex-wrap gap-2 pt-1">
                  {activeSeats.map((s) => {
                    const selected = routingMemberIds.includes(s.id);
                    return (
                      <button
                        key={s.id}
                        type="button"
                        onClick={() => toggleRoutingSeat(s.id)}
                        className={`h-7 px-2.5 rounded-lg text-xs font-medium border flex items-center gap-1.5 transition-all ${
                          selected
                            ? 'bg-[#EFF6FF] border-[#2563EB] text-[#1D4ED8] dark:bg-[#1E3A8A]/50 dark:border-[#3B82F6] dark:text-[#93C5FD]'
                            : 'bg-white border-[#CBD5E1] text-[#64748B] hover:border-[#94A3B8] dark:bg-[#121826] dark:border-[#2A3448] dark:text-[#94A3B8]'
                        }`}
                      >
                        {selected && <Check className="w-3 h-3" />}
                        <span>{s.display_name}</span>
                      </button>
                    );
                  })}
                  {routingMemberIds.length === 0 && (
                    <span className="text-[11.5px] text-[#94A3B8] self-center">
                      未指定特定成员时默认在全体启用坐席间轮询
                    </span>
                  )}
                </div>
              )}
            </div>
          )}

          <div className="pt-2 flex items-center justify-end gap-2.5">
            <button
              type="button"
              disabled={savingEdit}
              onClick={() => setEditingChannel(null)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={savingEdit} className="ui-btn-primary">
              {savingEdit ? '正在探测并切换...' : '保存并应用'}
            </button>
          </div>
        </form>
      </Modal>

      {/* 新增消息通道弹窗 */}
      <Modal
        open={createOpen}
        onClose={() => setCreateOpen(false)}
        title="新增消息通道"
        subtitle="支持 WhatsApp 手机扫码（无 24h 限制）与 Meta 官方 Cloud API 接入"
        maxWidth="max-w-lg"
      >
        <form onSubmit={handleCreate} className="space-y-4 max-h-[76vh] overflow-y-auto pr-1">
          <div className="grid grid-cols-2 gap-2.5">
            <button
              type="button"
              onClick={() => setChannelType('personal_qr')}
              className={`p-3 rounded-xl border text-left transition-all ${
                channelType === 'personal_qr'
                  ? 'border-[#2563EB] bg-[#EFF6FF]/70 dark:bg-[#1E3A8A]/30'
                  : 'border-[#E2E8F0] dark:border-[#222B3C] hover:border-[#94A3B8]'
              }`}
            >
              <div className="text-xs font-semibold text-[#0F172A] dark:text-white flex items-center gap-1.5">
                <Smartphone className="w-3.5 h-3.5 text-[#2563EB]" />
                <span>WA 手机扫码接入</span>
              </div>
              <div className="text-[11.5px] text-[#64748B] mt-1">
                WhatsApp 主号/私号扫码，无 24h 限制
              </div>
            </button>

            <button
              type="button"
              onClick={() => setChannelType('waba_api')}
              className={`p-3 rounded-xl border text-left transition-all ${
                channelType === 'waba_api'
                  ? 'border-emerald-600 bg-emerald-50/70 dark:bg-emerald-950/30'
                  : 'border-[#E2E8F0] dark:border-[#222B3C] hover:border-[#94A3B8]'
              }`}
            >
              <div className="text-xs font-semibold text-[#0F172A] dark:text-white flex items-center gap-1.5">
                <Cloud className="w-3.5 h-3.5 text-emerald-600" />
                <span>WA 官方 Cloud API</span>
              </div>
              <div className="text-[11.5px] text-[#64748B] mt-1">
                Meta 官方接口，启用 24h 客服窗口校验
              </div>
            </button>
          </div>

          <div className="space-y-1.5">
            <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
              通道识别名称
            </label>
            <input
              type="text"
              required
              autoFocus
              placeholder={
                channelType === 'waba_api'
                  ? '例如：Meta 官方官网客服 API 号'
                  : '例如：北美独立站官网主号（扫码）'
              }
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-full ui-input"
            />
          </div>

          {channelType === 'waba_api' && (
            <div className="p-3.5 rounded-xl bg-emerald-50/55 dark:bg-emerald-950/20 border border-emerald-200/80 dark:border-emerald-900/60 space-y-3">
              <div className="space-y-1">
                <label className="block text-xs font-medium text-[#475569] dark:text-[#94A3B8]">
                  Meta Webhook 回调地址（创建后填入 Meta 开发者后台）
                </label>
                <div className="flex items-center gap-1.5">
                  <input
                    type="text"
                    readOnly
                    value={webhookCallbackUrl}
                    className="flex-1 ui-input font-mono text-xs bg-white/80 dark:bg-[#0D121D]"
                  />
                  <button
                    type="button"
                    onClick={() => copyToClipboard(webhookCallbackUrl, 'Webhook 回调地址')}
                    className="ui-btn-secondary h-9 px-2.5 text-xs shrink-0"
                  >
                    <Copy className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    Phone Number ID *
                  </label>
                  <input
                    type="text"
                    required
                    placeholder="398120495812345"
                    value={wabaPhoneNumberId}
                    onChange={(e) => setWabaPhoneNumberId(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    WABA Business ID (选填)
                  </label>
                  <input
                    type="text"
                    placeholder="102938475610293"
                    value={wabaBusinessId}
                    onChange={(e) => setWabaBusinessId(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
              </div>

              <div className="space-y-1">
                <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                  Permanent Access Token *
                </label>
                <input
                  type="password"
                  required
                  placeholder="粘贴 Meta 永久访问令牌 EAAG..."
                  value={wabaAccessToken}
                  onChange={(e) => setWabaAccessToken(e.target.value)}
                  className="w-full ui-input font-mono text-xs"
                />
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    Webhook Verify Token
                  </label>
                  <div className="flex items-center gap-1">
                    <input
                      type="text"
                      value={wabaVerifyToken}
                      onChange={(e) => setWabaVerifyToken(e.target.value)}
                      className="flex-1 ui-input font-mono text-xs"
                    />
                    <button
                      type="button"
                      onClick={() => copyToClipboard(wabaVerifyToken, 'Verify Token')}
                      className="ui-btn-secondary h-9 px-2 text-xs shrink-0"
                    >
                      <Copy className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    App Secret（Webhook 验签，选填）
                  </label>
                  <input
                    type="password"
                    placeholder="用于校验 X-Hub-Signature-256"
                    value={wabaAppSecret}
                    onChange={(e) => setWabaAppSecret(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    显示手机号 (选填)
                  </label>
                  <input
                    type="text"
                    placeholder="+1 415 555 0100"
                    value={wabaPhone}
                    onChange={(e) => setWabaPhone(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <label className="block text-xs font-medium text-[#334155] dark:text-[#CBD5E1]">
                    Graph API Base URL
                  </label>
                  <input
                    type="text"
                    value={wabaBaseUrl}
                    onChange={(e) => setWabaBaseUrl(e.target.value)}
                    className="w-full ui-input font-mono text-xs"
                  />
                </div>
              </div>
            </div>
          )}

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                协同运营模式
              </label>
              <SelectField
                value={shareMode}
                onChange={(e) => setShareMode(e.target.value as any)}
              >
                <option value="shared_main">团队公共主号（轮询派单）</option>
                <option value="bound_private">员工绑定跟进号（个人私号）</option>
              </SelectField>
            </div>

            <div className="space-y-1.5">
              <label className="block text-[13px] font-medium text-[#334155] dark:text-[#CBD5E1]">
                私号归属坐席
              </label>
              <SelectField
                disabled={shareMode !== 'bound_private'}
                value={ownerUserId}
                onChange={(e) => setOwnerUserId(e.target.value)}
              >
                <option value="">
                  {shareMode === 'bound_private' ? '默认绑定至当前账号' : '公共主号全员共享'}
                </option>
                {seats.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.display_name} ({s.username})
                  </option>
                ))}
              </SelectField>
            </div>
          </div>

          {renderNetworkRouteSection({
            mode: netMode,
            setMode: setNetMode,
            inputMode: proxyInputMode,
            setInputMode: setProxyInputMode,
            urlValue: proxyUrl,
            setUrlValue: setProxyUrl,
            fieldsValue: proxyFields,
            setFieldsValue: setProxyFields,
            hintText:
              '填入代理后若探针检测不可达将立即硬熔断挂起，绝不回退宿主机原生 IP；兼容海外独立静态 SOCKS5/HTTP 及本地 SSH/Clash 端口。',
          })}

          <div className="pt-2 flex items-center justify-end gap-2.5">
            <button
              type="button"
              onClick={() => setCreateOpen(false)}
              className="ui-btn-secondary"
            >
              取消
            </button>
            <button type="submit" disabled={submitting} className="ui-btn-primary">
              {submitting ? '正在创建...' : '创建通道'}
            </button>
          </div>
        </form>
      </Modal>

      {/* 扫码关联弹窗 */}
      <Modal
        open={!!pairingChannel}
        onClose={() => setPairingChannel(null)}
        title={`扫码关联：${pairingChannel?.name || ''}`}
        subtitle="使用手机 WhatsApp 扫描下方加密配对二维码"
        maxWidth="max-w-md"
      >
        <div className="space-y-5">
          {pairingChannel && !pairingChannel.proxy_url && (
            <div className="p-3 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-900/60 text-xs text-amber-800 dark:text-amber-300 leading-relaxed">
              当前通道未绑定代理地址，正使用本机网络直连。生产多号运营建议配置一号一固定住宅 IP。
            </div>
          )}
          {pairingChannel &&
            pairingChannel.device_note !== 'SIMULATED' &&
            (() => {
              const key = normalizeProxyKey(pairingChannel.proxy_url);
              if (!key) return null;
              const peers = channels.filter(
                (other) =>
                  other.id !== pairingChannel.id &&
                  other.device_note !== 'SIMULATED' &&
                  normalizeProxyKey(other.proxy_url) === key
              );
              if (peers.length === 0) return null;
              return (
                <div className="p-3 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-900/60 text-xs text-amber-800 dark:text-amber-300 leading-relaxed flex items-start gap-2">
                  <ShieldAlert className="w-4 h-4 shrink-0 mt-0.5 text-amber-600 dark:text-amber-400" />
                  <div>
                    <p className="font-semibold">
                      同代理关联风控预警：该通道与 {peers.map((p) => `「${p.name}」`).join('、')} 共用相同代理出口（{maskProxyPasswordInUrl(pairingChannel.proxy_url || '')}）。
                    </p>
                    <p className="mt-1 opacity-90">
                      多账号共享同一代理出口在登录及首次陌生触达时极易触发平台关联风控；建议为每个真实账号分配独立住宅代理（仍可继续登录，不会拦截）。
                      {isLoopbackProxy(pairingChannel.proxy_url) &&
                        ' 检测到本地回环代理（127.0.0.1 / localhost），请确保代理客户端已为不同通道分流独立远端节点。'}
                    </p>
                  </div>
                </div>
              );
            })()}

          <div className="aspect-square w-60 mx-auto rounded-2xl border border-[#E2E8F0] dark:border-[#222B3C] bg-white flex items-center justify-center p-4 shadow-inner">
            {qrImg ? (
              <img
                src={qrImg}
                alt="WhatsApp Pairing QR"
                className="w-full h-full object-contain"
              />
            ) : (
              <div className="text-xs text-[#94A3B8] text-center px-4">
                正在与 WhatsApp 节点握手生成配对二维码...
              </div>
            )}
          </div>

          <ol className="text-xs text-[#64748B] dark:text-[#94A3B8] space-y-1.5 list-decimal list-inside bg-[#F8FAFC] dark:bg-[#0D121D] p-3.5 rounded-xl border border-[#E2E8F0] dark:border-[#222B3C]">
            <li>在手机上打开 WhatsApp 应用设置</li>
            <li>进入「已关联的设备」并点击「关联新设备」</li>
            <li>对准上方二维码扫描，成功后窗口将自动关闭</li>
          </ol>
        </div>
      </Modal>
    </div>
  );
};
