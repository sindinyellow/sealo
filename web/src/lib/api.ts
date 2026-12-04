export interface User {
  id: number;
  username: string;
  display_name: string;
  role: 'admin' | 'manager' | 'agent';
  group_name?: string;
  wecom_userid?: string;
  avatar_url?: string;
  has_custom_avatar?: boolean;
  is_active: boolean;
  last_login_at?: string;
  created_at: string;
}

export interface AIConfig {
  enabled: boolean;
  base_url: string;
  api_key: string;
  model: string;
  auto_reply_enabled: boolean;
  auto_enable_new_leads: boolean;
  debounce_seconds: number;
  auto_pause_on_human: boolean;
  company_persona: string;
  knowledge_base: string;
  handoff_rules: string;
  auto_reply_system_prompt?: string;
  human_like_reply?: boolean;
  max_reply_bubbles?: number;
  inter_bubble_delay_ms?: number;
  embedding_enabled?: boolean;
  embedding_base_url?: string;
  embedding_api_key?: string;
  embedding_model?: string;
  knowledge_top_k?: number;
  knowledge_min_score?: number;
}

export interface KnowledgeCategory {
  id: number;
  name: string;
  color: string;
  sort_order: number;
  item_count?: number;
  created_at: string;
  updated_at: string;
}

export interface KnowledgeItem {
  id: number;
  item_type: 'faq' | 'article';
  category: string;
  title: string;
  aliases: string;
  keywords: string;
  content: string;
  source_name?: string;
  enabled: boolean;
  chunk_count: number;
  embed_status: 'none' | 'pending' | 'ready' | 'failed';
  embed_model?: string;
  embed_error?: string;
  hit_count: number;
  last_hit_at?: string;
  created_at: string;
  updated_at: string;
}

export interface KnowledgeChunk {
  id: number;
  item_id: number;
  chunk_index: number;
  chunk_text: string;
  token_estimate: number;
  embedding_dim: number;
  embed_model?: string;
  created_at: string;
}

export interface KnowledgeReindexStatus {
  running: boolean;
  total: number;
  processed: number;
  succeeded: number;
  failed: number;
  last_error?: string;
  model?: string;
  started_at?: string;
  finished_at?: string;
}

export interface KnowledgeOverview {
  stats: {
    total_items: number;
    enabled_items: number;
    total_chunks: number;
    embedded_items: number;
    failed_items: number;
    pending_items: number;
    total_hits: number;
  };
  categories: KnowledgeCategory[];
  reindex: KnowledgeReindexStatus;
  embedding_ready: boolean;
  embedding_model?: string;
}

export interface KnowledgeSearchResult {
  item_id: number;
  item_type: 'faq' | 'article';
  category: string;
  title: string;
  aliases?: string;
  keywords?: string;
  matched_chunk: string;
  full_content: string;
  final_score: number;
  vector_score: number;
  lexical_score: number;
  retrieval_mode: string;
  embed_model?: string;
}

export interface AutoReplyDecision {
  should_reply: boolean;
  reply_text: string;
  reply_segments?: string[];
  zh_translation: string;
  zh_segments?: string[];
  need_human: boolean;
  handoff_reason: string;
  is_demo: boolean;
}

export interface PlaygroundResult {
  decision: AutoReplyDecision;
  retrieved_hits: KnowledgeSearchResult[];
  retrieval_mode: string;
  tool_traces: ToolTrace[];
  shield_blocked: boolean;
  shield_reason?: string;
  shield_token?: string;
  effective_lang: string;
  duration_ms: number;
}

export interface ToolTrace {
  tool: string;
  args?: string;
  result_summary?: string;
  error?: string;
  duration_ms: number;
}

export interface AIPendingDraft {
  id: number;
  session_key: string;
  user_id: number;
  contact_id: number;
  contact_name: string;
  channel_id: number;
  channel_name: string;
  target_lang: string;
  chinese_draft: string;
  final_text: string;
  status: 'pending' | 'sending' | 'sent' | 'cancelled' | 'expired' | 'failed' | 'delivery_unknown';
  sent_message_id?: number;
  sending_started_at?: string;
  delivery_error?: string;
  expires_at: string;
  created_at: string;
  updated_at: string;
}

export interface AICopilotMessage {
  id: number;
  session_key: string;
  user_id: number;
  role: 'user' | 'assistant';
  content: string;
  tool_calls_json?: string;
  draft_id?: number;
  draft?: AIPendingDraft;
  created_at: string;
}

export interface AIRunLog {
  id: number;
  session_key: string;
  profile: string;
  entry_channel: string;
  actor_user_id?: number;
  contact_id?: number;
  model_name: string;
  input_summary: string;
  system_prompt?: string;
  user_prompt?: string;
  tool_calls_json?: string;
  output_summary: string;
  status: string;
  duration_ms: number;
  created_at: string;
}

export type QualStatus = 'unprocessed' | 'key' | 'valid' | 'nurture' | 'invalid';

export type ChannelType = 'personal_qr' | 'waba_api';

export interface WAChannel {
  id: number;
  name: string;
  channel_type: ChannelType;
  share_mode: 'shared_main' | 'bound_private';
  owner_user_id?: number;
  jid: string;
  phone: string;
  proxy_url: string;
  circuit_state: 'closed' | 'tripped';
  circuit_reason: string;
  status: 'qr_wait' | 'online' | 'offline' | 'kicked';
  device_note: string;
  avatar_url?: string;
  waba_phone_number_id?: string;
  waba_business_id?: string;
  waba_base_url?: string;
  has_waba_token?: boolean;
  has_waba_app_secret?: boolean;
  waba_token_preview?: string;
  waba_verify_token?: string;
  created_at: string;
}

export interface GroupCollaboratorBrief {
  user_id: number;
  display_name: string;
  username: string;
  role: string;
  avatar_url?: string;
  is_manual: boolean;
  is_private_in: boolean;
}

export interface ContactItem {
  id: number;
  is_group?: boolean;
  group_jid?: string;
  group_topic?: string;
  member_count?: number;
  display_name: string;
  primary_phone: string;
  email: string;
  country_code: string;
  timezone: string;
  avatar_url?: string;
  owner_user_id?: number;
  first_source_channel_id?: number;
  stage: string;
  qual_status?: QualStatus;
  preferred_lang?: string;
  ai_takeover?: boolean;
  is_pinned?: boolean;
  is_crm_archived?: boolean;
  crm_archived_at?: string;
  crm_archived_by?: number;
  is_personal_ignored?: boolean;
  tags?: string[];
  notes?: string;
  channel_count: number;
  unread_count: number;
  last_msg_preview: string;
  last_msg_direction?: 'in' | 'out' | string;
  last_msg_at?: string;
  last_msg_sent_at?: string;
  unreplied_minutes?: number;
  last_channel_mode?: 'shared_main' | 'bound_private' | string;
  last_channel_type?: ChannelType | string;
  has_shared_main?: boolean;
  has_private_channel?: boolean;
  has_waba_api?: boolean;
  owner_name?: string;
  collaborators?: GroupCollaboratorBrief[];
  collaborator_user_ids?: number[];
  private_joined_user_ids?: number[];
  participant_user_ids?: number[];
  last_whisper_id?: number;
  last_whisper_author_id?: number;
  last_whisper_author?: string;
  last_whisper_preview?: string;
  last_whisper_at?: string;
}

export interface ContactFollowUp {
  id: number;
  contact_id: number;
  author_user_id?: number;
  author_name: string;
  entry_type: 'manual' | 'whisper' | 'system';
  content: string;
  created_at: string;
}

export interface ChannelWindowMeta {
  channel_id: number;
  channel_type?: ChannelType | string;
  requires_24h_window?: boolean;
  window_open?: boolean;
  has_inbound: boolean;
  has_history?: boolean;
  message_count?: number;
  last_inbound_at?: string;
  window_remaining_sec: number;
  can_reach?: boolean;
  unreachable_reason?: string;
}

export interface InboxSeatNode {
  user_id: number;
  display_name: string;
  username: string;
  role: string;
  group_name: string;
  avatar_url?: string;
  contact_count: number;
  has_private_channel: boolean;
  private_channel_online: boolean;
  private_channel_name?: string;
}

export interface InboxAdminBrief {
  user_id: number;
  display_name: string;
}

export interface InboxTreeResponse {
  pool_counts: {
    all: number;
    mine?: number;
    groups?: number;
    ai_takeover?: number;
    pool_unassigned: number;
    pool_key: number;
    pool_valid: number;
    pool_nurture: number;
    pool_invalid: number;
  };
  seats: InboxSeatNode[];
  admins?: InboxAdminBrief[];
}

export interface ContactIdentity {
  id: number;
  contact_id: number;
  id_type: 'pn_jid' | 'lid_jid' | 'wa_group';
  id_value: string;
  raw_phone: string;
  extra?: string;
}

export interface MessageReactionItem {
  actor_key: string;
  actor_name?: string;
  from_me: boolean;
  user_id?: number;
  emoji: string;
  updated_at: number;
}

export interface TimelineMessage {
  id: number;
  conversation_id: number;
  contact_id: number;
  channel_id: number;
  channel_name: string;
  channel_type?: ChannelType | string;
  share_mode: 'shared_main' | 'bound_private';
  wa_msg_id: string;
  direction: 'in' | 'out';
  source: 'customer' | 'workbench' | 'mobile_app' | 'ai';
  sender_user_id?: number;
  sender_name?: string;
  participant_name?: string;
  sender_phone?: string;
  sender_jid?: string;
  msg_type: string;
  content: string;
  quote_preview?: string;
  media_url?: string;
  translated_text: string;
  ack_status: string;
  is_revoked: boolean;
  revoked_at?: string;
  risk_flag: string;
  reactions?: MessageReactionItem[];
  sent_at: string;
}

export interface RiskAlert {
  id: number;
  severity: 'critical' | 'high' | 'warn';
  event_type: string;
  channel_id?: number;
  actor_user_id?: number;
  contact_id?: number;
  message_id?: number;
  summary: string;
  is_resolved: boolean;
  created_at: string;
}

export interface PaymentWhitelist {
  id: number;
  category: 'paypal_email' | 'bank_account' | 'domain' | 'crypto_addr';
  pattern: string;
  label: string;
  enabled: boolean;
  created_at: string;
}

export type AlertNotifierProvider = 'wecom' | 'feishu' | 'dingtalk' | 'webhook';

export type AlertMinSeverity = 'critical' | 'high' | 'all';

export interface AlertNotifier {
  id: number;
  name: string;
  provider: AlertNotifierProvider;
  proxy_url?: string;
  min_severity: AlertMinSeverity;
  enabled: boolean;
  last_sent_at?: string;
  last_status?: 'ok' | 'error' | '';
  last_error?: string;
  has_webhook_url?: boolean;
  webhook_url_preview?: string;
  has_secret?: boolean;
  secret_preview?: string;
  created_at: string;
  updated_at: string;
}

export interface WorkspaceStats {
  active_seats: number;
  total_channels: number;
  open_alerts: number;
}

export interface DashboardOverview {
  kpis: {
    total_contacts: number;
    today_new_contacts: number;
    won_contacts: number;
    following_contacts: number;
    lost_contacts: number;
    unread_messages: number;
    today_inbound_msgs: number;
    today_outbound_msgs: number;
    online_channels: number;
    total_channels: number;
    tripped_channels: number;
    open_alerts: number;
    shield_blocked_total: number;
    revoked_captured_total: number;
  };
  trend_7d: {
    date: string;
    new_contacts: number;
    inbound_msgs: number;
    outbound_msgs: number;
    risk_events: number;
  }[];
  stage_breakdown: {
    stage: string;
    label: string;
    color?: string;
    category?: string;
    count: number;
  }[];
  top_countries: {
    country_code: string;
    count: number;
  }[];
  seat_leaderboard: {
    user_id: number;
    display_name: string;
    username: string;
    role: string;
    avatar_url?: string;
    owned_contacts: number;
    won_contacts: number;
    outbound_msgs_7d: number;
    unread_pending: number;
    risk_count: number;
  }[];
  channels: WAChannel[];
  recent_alerts: RiskAlert[];
}

const TOKEN_KEY = 'sealo_auth_token';

export function getStoredToken(): string | null {
  return localStorage.getItem(TOKEN_KEY);
}

export function setStoredToken(token: string | null) {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_KEY);
  }
}

export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getStoredToken();
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(init.headers as Record<string, string> | undefined),
  };
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }

  const res = await fetch(path, { ...init, headers });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || `请求失败 (${res.status})`) as Error & {
      code?: string;
      status?: number;
    };
    err.code = data.code;
    err.status = res.status;
    throw err;
  }
  return data as T;
}

export async function apiUpload<T>(path: string, formData: FormData): Promise<T> {
  const token = getStoredToken();
  const headers: Record<string, string> = {};
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }
  const res = await fetch(path, {
    method: 'POST',
    headers,
    body: formData,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || `上传失败 (${res.status})`) as Error & {
      code?: string;
      status?: number;
    };
    err.code = data.code;
    err.status = res.status;
    throw err;
  }
  return data as T;
}

export function buildMediaURL(mediaUrl?: string): string {
  if (!mediaUrl) return '';
  if (!mediaUrl.startsWith('/api/')) return mediaUrl;
  if (/[?&]token=/.test(mediaUrl)) return mediaUrl;
  const token = getStoredToken();
  if (!token) return mediaUrl;
  const sep = mediaUrl.includes('?') ? '&' : '?';
  return `${mediaUrl}${sep}token=${encodeURIComponent(token)}`;
}

export interface CreateCrmContactPayload {
  display_name?: string;
  primary_phone: string;
  email?: string;
  country_code?: string;
  timezone?: string;
  owner_user_id?: number | null;
  stage?: string;
  qual_status?: QualStatus;
  preferred_lang?: string;
  tags?: string[];
  notes?: string;
}

export interface BatchCrmContactsPayload {
  contact_ids: number[];
  action:
    | 'assign'
    | 'release_pool'
    | 'update_stage'
    | 'update_qual'
    | 'add_tags'
    | 'remove_tags'
    | 'remove_crm';
  target_user_id?: number;
  stage?: string;
  qual_status?: QualStatus;
  tags?: string[];
}

export interface ArchiveCrmContactPayload {
  archived: boolean;
  display_name?: string;
  stage?: string;
  qual_status?: QualStatus;
  tags?: string[];
}

export async function apiDownloadBlob(path: string, fallbackFilename: string): Promise<void> {
  const token = getStoredToken();
  const headers: Record<string, string> = {};
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }
  const res = await fetch(path, { method: 'GET', headers });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    throw new Error(errData.error || `导出失败 (${res.status})`);
  }
  const blob = await res.blob();
  const disposition = res.headers.get('Content-Disposition') || '';
  const match = disposition.match(/filename="?([^"]+)"?/i);
  const filename = match?.[1] || fallbackFilename;

  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}
