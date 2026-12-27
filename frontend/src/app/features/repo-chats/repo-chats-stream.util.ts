import type { ZBadgeStatus } from 'zenit-ui';
import type {
  BusEvent,
  RepoChatMessage,
  RepoChatQuestion,
  RepoChatQuestionAnswer,
  RepoChatQuestionOption,
  RepoChatSession,
  RepoChatToolCall,
} from '../../core/models';

export type RepoChatViewMode = 'split' | 'focus';

export interface QuestionDraft {
  selectedLabels: string[];
  customText: string;
}

export interface PreparedBatchAnswerItem {
  layerId: string;
  repoName: string;
  answers: RepoChatQuestionAnswer[];
}

export interface RepoChatEventResult {
  sessions: RepoChatSession[];
  reload?: boolean;
  clearDraftsLayerId?: string;
  scrollLayerId?: string;
  scrollForce?: boolean;
}

export const ROLE_LABELS: Readonly<Record<string, string>> = {
  backend: 'Backend',
  frontend: 'Frontend',
  daemon: 'Daemon',
  agent: 'Daemon',
  'ui-lib': 'UI-Lib',
  uilib: 'UI-Lib',
  library: 'UI-Lib',
  lib: 'UI-Lib',
  shared: 'Shared',
  cli: 'CLI',
  worker: 'Worker',
  infra: 'Infra',
  devops: 'DevOps',
  mobile: 'Mobile',
  docs: 'Docs',
  orchestrator: 'Steuerer',
  steuerer: 'Steuerer',
  hub: 'Steuerer',
  root: 'Workspace',
};

const EMPTY_DRAFT: QuestionDraft = {
  selectedLabels: [],
  customText: '',
};

const NUMBER_FORMATTER = new Intl.NumberFormat('de-DE');
const COST_FORMATTER = new Intl.NumberFormat('de-DE', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 4,
});

export function normalizeQuestions(list?: RepoChatQuestion[] | null): RepoChatQuestion[] {
  if (!Array.isArray(list)) return [];
  return list.map((q, idx) => ({
    ...q,
    id: q.id?.trim() || `q-${idx}`,
    options: Array.isArray(q.options)
      ? q.options.map((opt, optIdx) => ({
          ...opt,
          id: opt.id?.trim() || `opt-${idx}-${optIdx}`,
        }))
      : [],
  }));
}

export function normalizeSession(s: RepoChatSession): RepoChatSession {
  const rawMessages = Array.isArray(s.messages) ? s.messages : [];
  const messages = rawMessages.map((msg) =>
    Array.isArray(msg.questions)
      ? { ...msg, questions: normalizeQuestions(msg.questions) }
      : msg,
  );
  return {
    ...s,
    messages,
    pendingQuestions: normalizeQuestions(s.pendingQuestions),
    resumeCommand: s.resumeCommand ?? '',
  };
}

/**
 * Preserves already-streamed live deltas when an HTTP response arrives slightly
 * after the first WebSocket chunks for the same active message.
 */
export function mergeSingleSession(cur: RepoChatSession, inc: RepoChatSession): RepoChatSession {
  if (
    cur.status === 'RUNNING' &&
    inc.status === 'RUNNING' &&
    cur.activeMessageId &&
    cur.activeMessageId === inc.activeMessageId
  ) {
    const curMsg = cur.messages.find((m) => m.id === cur.activeMessageId);
    const incMsg = inc.messages.find((m) => m.id === inc.activeMessageId);
    if (curMsg && incMsg) {
      const curLen = curMsg.content.length;
      const incLen = incMsg.content.length;
      const curTools = curMsg.toolCalls ?? [];
      const incTools = incMsg.toolCalls ?? [];
      if (curLen > incLen || curTools.length > incTools.length) {
        return {
          ...inc,
          messages: inc.messages.map((m) =>
            m.id === inc.activeMessageId
              ? {
                  ...m,
                  content: curLen > incLen ? curMsg.content : m.content,
                  toolCalls: curTools.length > incTools.length ? curTools : m.toolCalls,
                }
              : m,
          ),
        };
      }
    }
  }

  // If a WS done/error event already completed this exact turn before the POST /send response returned.
  if (
    cur.status !== 'RUNNING' &&
    inc.status === 'RUNNING' &&
    cur.updatedAt &&
    inc.updatedAt &&
    Date.parse(cur.updatedAt) > Date.parse(inc.updatedAt) &&
    cur.messages.length >= inc.messages.length
  ) {
    return cur;
  }

  return inc;
}

export function upsertSessionInList(
  list: RepoChatSession[],
  incoming: RepoChatSession,
  authoritative = true,
): RepoChatSession[] {
  const normalized = normalizeSession(incoming);
  const idx = list.findIndex((s) => s.layerId === normalized.layerId);
  if (idx === -1) {
    return [...list, normalized];
  }
  const merged = authoritative ? normalized : mergeSingleSession(list[idx], normalized);
  return list.map((s, i) => (i === idx ? merged : s));
}

export function upsertSessionsInList(
  current: RepoChatSession[],
  incoming: RepoChatSession[],
  authoritative = false,
): RepoChatSession[] {
  const normalizedList = incoming.map((s) => normalizeSession(s));
  const incomingByLayer = new Map(normalizedList.map((s) => [s.layerId, s]));
  const next = current.map((cur) => {
    const inc = incomingByLayer.get(cur.layerId);
    if (!inc) return cur;
    incomingByLayer.delete(cur.layerId);
    return authoritative ? inc : mergeSingleSession(cur, inc);
  });
  for (const extra of incomingByLayer.values()) {
    next.push(extra);
  }
  return next;
}

export function mergeServerSessionsInList(
  current: RepoChatSession[],
  incoming: RepoChatSession[],
): RepoChatSession[] {
  const normalizedList = incoming.map((s) => normalizeSession(s));
  const currentByLayer = new Map(current.map((s) => [s.layerId, s]));
  return normalizedList.map((inc) => {
    const cur = currentByLayer.get(inc.layerId);
    return cur ? mergeSingleSession(cur, inc) : inc;
  });
}

export function appendDeltaToSessions(
  list: RepoChatSession[],
  layerId: string,
  delta: string,
  fullContent: string | undefined,
  messageId: string,
  providerSessionId: string,
  resumeCommand: string,
  ev: BusEvent,
  fallbackTimestamp: string = new Date().toISOString(),
  fallbackIdSuffix: string = String(Date.now()),
): RepoChatSession[] {
  return list.map((session) => {
    if (session.layerId !== layerId) return session;
    const messages = [...session.messages];
    const targetId = messageId || session.activeMessageId || '';
    let idx = targetId ? messages.findIndex((m) => m.id === targetId) : -1;
    if (idx === -1 && messages.length > 0 && messages[messages.length - 1].role === 'assistant') {
      idx = messages.length - 1;
    }

    const nextProviderSessionId = providerSessionId || session.providerSessionId;
    const nextResumeCommand = resumeCommand || session.resumeCommand;

    if (idx === -1) {
      const newId = targetId || `live-${ev.id || fallbackIdSuffix}`;
      messages.push({
        id: newId,
        role: 'assistant',
        content: fullContent ?? delta,
        provider: ev.provider || session.provider,
        model: session.model,
        createdAt: ev.timestamp || fallbackTimestamp,
      });
      return {
        ...session,
        status: 'RUNNING',
        activeMessageId: newId,
        providerSessionId: nextProviderSessionId,
        resumeCommand: nextResumeCommand,
        messages,
        updatedAt: ev.timestamp || session.updatedAt,
      };
    }

    const existing = messages[idx];
    const nextContent =
      fullContent !== undefined && fullContent.length >= existing.content.length
        ? fullContent
        : `${existing.content}${delta}`;
    messages[idx] = {
      ...existing,
      content: nextContent,
    };
    return {
      ...session,
      status: 'RUNNING',
      activeMessageId: existing.id,
      providerSessionId: nextProviderSessionId,
      resumeCommand: nextResumeCommand,
      messages,
      updatedAt: ev.timestamp || session.updatedAt,
    };
  });
}

export function appendToolCallToSessions(
  list: RepoChatSession[],
  layerId: string,
  toolCall: RepoChatToolCall,
  messageId: string,
  ev: BusEvent,
  fallbackTimestamp: string = new Date().toISOString(),
  fallbackIdSuffix: string = String(Date.now()),
): RepoChatSession[] {
  return list.map((session) => {
    if (session.layerId !== layerId) return session;
    const messages = [...session.messages];
    const targetId = messageId || session.activeMessageId || '';
    let idx = targetId ? messages.findIndex((m) => m.id === targetId) : -1;
    if (idx === -1 && messages.length > 0 && messages[messages.length - 1].role === 'assistant') {
      idx = messages.length - 1;
    }

    if (idx === -1) {
      const newId = targetId || `live-${ev.id || fallbackIdSuffix}`;
      messages.push({
        id: newId,
        role: 'assistant',
        content: '',
        toolCalls: [toolCall],
        provider: ev.provider || session.provider,
        model: session.model,
        createdAt: ev.timestamp || fallbackTimestamp,
      });
      return {
        ...session,
        status: 'RUNNING',
        activeMessageId: newId,
        messages,
        updatedAt: ev.timestamp || session.updatedAt,
      };
    }

    const existing = messages[idx];
    const prevCalls = existing.toolCalls ?? [];
    const duplicate = prevCalls.some(
      (c) =>
        c.name === toolCall.name &&
        c.detail === toolCall.detail &&
        c.timestamp === toolCall.timestamp,
    );
    if (duplicate) return session;

    messages[idx] = {
      ...existing,
      toolCalls: [...prevCalls, toolCall],
    };
    return {
      ...session,
      status: 'RUNNING',
      activeMessageId: existing.id,
      messages,
      updatedAt: ev.timestamp || session.updatedAt,
    };
  });
}

export function reduceRepoChatEvent(
  current: RepoChatSession[],
  ev: BusEvent,
  fallbackTimestamp: string = new Date().toISOString(),
): RepoChatEventResult {
  const data = ev.data ?? {};
  const kind = typeof data['kind'] === 'string' ? data['kind'] : '';
  const sessionObj = data['session'] as RepoChatSession | undefined;
  const layerId =
    (typeof data['layerId'] === 'string' ? data['layerId'] : '') || sessionObj?.layerId || '';

  if (kind === 'questions') {
    if (sessionObj && sessionObj.layerId) {
      return {
        sessions: upsertSessionInList(current, sessionObj, true),
        scrollLayerId: sessionObj.layerId,
        scrollForce: true,
      };
    }
    const rawQuestions = data['questions'] as RepoChatQuestion[] | undefined;
    if (layerId && Array.isArray(rawQuestions)) {
      const normalizedQuestions = normalizeQuestions(rawQuestions);
      return {
        sessions: current.map((s) =>
          s.layerId === layerId ? { ...s, pendingQuestions: normalizedQuestions } : s,
        ),
        scrollLayerId: layerId,
        scrollForce: true,
      };
    }
    return { sessions: current, reload: true };
  }

  if (
    kind === 'start' ||
    kind === 'done' ||
    kind === 'error' ||
    kind === 'reset' ||
    kind === 'stop'
  ) {
    const clearDraftsLayerId = kind === 'reset' && layerId ? layerId : undefined;
    if (sessionObj && sessionObj.layerId) {
      const normalized = normalizeSession(sessionObj);
      const hasNewQuestions = kind === 'done' && pendingQuestionsFor(normalized).length > 0;
      return {
        sessions: upsertSessionInList(current, normalized, kind !== 'start'),
        clearDraftsLayerId,
        scrollLayerId: sessionObj.layerId,
        scrollForce: hasNewQuestions,
      };
    }
    if (kind === 'done' || kind === 'error' || kind === 'reset') {
      return { sessions: current, clearDraftsLayerId, reload: true };
    }
    return { sessions: current, clearDraftsLayerId };
  }

  if (kind === 'delta' && layerId) {
    const delta =
      typeof data['delta'] === 'string'
        ? data['delta']
        : typeof ev.message === 'string'
          ? ev.message
          : '';
    const fullContent = typeof data['content'] === 'string' ? data['content'] : undefined;
    if (!delta && !fullContent) {
      return { sessions: current };
    }
    const messageId = typeof data['messageId'] === 'string' ? data['messageId'] : '';
    const providerSessionId =
      typeof data['providerSessionId'] === 'string' ? data['providerSessionId'] : '';
    const resumeCommand =
      typeof data['resumeCommand'] === 'string' ? data['resumeCommand'] : '';
    return {
      sessions: appendDeltaToSessions(
        current,
        layerId,
        delta,
        fullContent,
        messageId,
        providerSessionId,
        resumeCommand,
        ev,
        fallbackTimestamp,
      ),
      scrollLayerId: layerId,
      scrollForce: false,
    };
  }

  if (kind === 'tool' && layerId) {
    const rawTool = data['toolCall'] as Partial<RepoChatToolCall> | undefined;
    const name =
      (typeof rawTool?.name === 'string' && rawTool.name) ||
      (typeof data['tool'] === 'string' && data['tool']) ||
      (typeof data['name'] === 'string' && data['name']) ||
      'tool';
    const detail =
      typeof rawTool?.detail === 'string'
        ? rawTool.detail
        : typeof data['detail'] === 'string'
          ? data['detail']
          : ev.message || undefined;
    const status =
      typeof rawTool?.status === 'string'
        ? rawTool.status
        : typeof data['status'] === 'string'
          ? data['status']
          : undefined;
    const timestamp =
      typeof rawTool?.timestamp === 'string' && rawTool.timestamp
        ? rawTool.timestamp
        : ev.timestamp || fallbackTimestamp;
    const messageId = typeof data['messageId'] === 'string' ? data['messageId'] : '';

    const baseSessions =
      sessionObj && sessionObj.layerId
        ? upsertSessionInList(current, sessionObj, false)
        : current;
    return {
      sessions: appendToolCallToSessions(
        baseSessions,
        layerId,
        { name, detail, status, timestamp },
        messageId,
        ev,
        fallbackTimestamp,
      ),
      scrollLayerId: layerId,
      scrollForce: false,
    };
  }

  return { sessions: current };
}

export function pendingQuestionsFor(session: RepoChatSession): RepoChatQuestion[] {
  const list = session.pendingQuestions ?? [];
  return list.filter((q) => !q.answered);
}

export function answeredQuestionsFor(msg: RepoChatMessage): RepoChatQuestion[] {
  const list = msg.questions ?? [];
  return list.filter((q) => Boolean(q.answered));
}

export function questionSourceLabel(source?: string): string {
  const normalized = (source || '').trim().toLowerCase();
  if (normalized === 'tool') return 'Interaktiv';
  if (normalized === 'markdown') return 'Erkannt';
  return source?.trim() || 'Erkannt';
}

export function questionDraftKey(layerId: string, questionId: string): string {
  return `${layerId}:${questionId}`;
}

export function getQuestionDraft(
  drafts: Readonly<Record<string, QuestionDraft>>,
  layerId: string,
  questionId: string,
): QuestionDraft {
  return drafts[questionDraftKey(layerId, questionId)] ?? EMPTY_DRAFT;
}

export function isOptionSelected(
  drafts: Readonly<Record<string, QuestionDraft>>,
  layerId: string,
  questionId: string,
  label: string,
): boolean {
  return getQuestionDraft(drafts, layerId, questionId).selectedLabels.includes(label);
}

export function hasQuestionDraft(
  drafts: Readonly<Record<string, QuestionDraft>>,
  layerId: string,
  questionId: string,
): boolean {
  const draft = getQuestionDraft(drafts, layerId, questionId);
  return draft.selectedLabels.length > 0 || draft.customText.trim().length > 0;
}

export function toggleQuestionOptionDraft(
  map: Record<string, QuestionDraft>,
  layerId: string,
  question: RepoChatQuestion,
  option: RepoChatQuestionOption,
): Record<string, QuestionDraft> {
  const key = questionDraftKey(layerId, question.id);
  const prev = map[key] ?? EMPTY_DRAFT;
  let nextLabels: string[];
  if (question.multiSelect) {
    nextLabels = prev.selectedLabels.includes(option.label)
      ? prev.selectedLabels.filter((l) => l !== option.label)
      : [...prev.selectedLabels, option.label];
  } else {
    const alreadyOnlySelected =
      prev.selectedLabels.length === 1 && prev.selectedLabels[0] === option.label;
    nextLabels = alreadyOnlySelected ? [] : [option.label];
  }
  if (nextLabels.length === 0 && !prev.customText.trim()) {
    if (!(key in map)) return map;
    const copy = { ...map };
    delete copy[key];
    return copy;
  }
  return {
    ...map,
    [key]: { ...prev, selectedLabels: nextLabels },
  };
}

export function setQuestionCustomTextDraft(
  map: Record<string, QuestionDraft>,
  layerId: string,
  questionId: string,
  value: string,
): Record<string, QuestionDraft> {
  const key = questionDraftKey(layerId, questionId);
  const prev = map[key] ?? EMPTY_DRAFT;
  if (prev.selectedLabels.length === 0 && !value) {
    if (!(key in map)) return map;
    const copy = { ...map };
    delete copy[key];
    return copy;
  }
  return {
    ...map,
    [key]: { ...prev, customText: value },
  };
}

export function clearQuestionDraftsForLayer(
  map: Record<string, QuestionDraft>,
  layerId: string,
): Record<string, QuestionDraft> {
  const prefix = `${layerId}:`;
  let changed = false;
  const next: Record<string, QuestionDraft> = {};
  for (const [key, val] of Object.entries(map)) {
    if (key.startsWith(prefix)) {
      changed = true;
    } else {
      next[key] = val;
    }
  }
  return changed ? next : map;
}

export function selectRecommendedDrafts(
  map: Record<string, QuestionDraft>,
  sessions: readonly RepoChatSession[],
): Record<string, QuestionDraft> {
  const next: Record<string, QuestionDraft> = { ...map };
  for (const session of sessions) {
    for (const q of pendingQuestionsFor(session)) {
      const recommended = q.options.filter((opt) => Boolean(opt.recommended));
      if (recommended.length === 0) continue;
      const key = questionDraftKey(session.layerId, q.id);
      const prev = next[key] ?? EMPTY_DRAFT;
      const labels = q.multiSelect
        ? recommended.map((o) => o.label)
        : [recommended[0].label];
      next[key] = { ...prev, selectedLabels: labels };
    }
  }
  return next;
}

export function buildLayerAnswers(
  drafts: Readonly<Record<string, QuestionDraft>>,
  session: RepoChatSession,
): RepoChatQuestionAnswer[] {
  const out: RepoChatQuestionAnswer[] = [];
  for (const q of pendingQuestionsFor(session)) {
    const draft = getQuestionDraft(drafts, session.layerId, q.id);
    const selectedLabels = draft.selectedLabels.map((l) => l.trim()).filter(Boolean);
    const customText = draft.customText.trim();
    if (selectedLabels.length === 0 && !customText) continue;
    const answer: RepoChatQuestionAnswer = {
      questionId: q.id,
      question: q.question,
    };
    if (selectedLabels.length > 0) answer.selectedLabels = selectedLabels;
    if (customText) answer.customText = customText;
    out.push(answer);
  }
  return out;
}

export function buildPreparedBatchItems(
  drafts: Readonly<Record<string, QuestionDraft>>,
  sessionsWithPending: readonly RepoChatSession[],
  answeringLayers: Readonly<Record<string, boolean>>,
): PreparedBatchAnswerItem[] {
  const items: PreparedBatchAnswerItem[] = [];
  for (const session of sessionsWithPending) {
    if (answeringLayers[session.layerId]) continue;
    const answers = buildLayerAnswers(drafts, session);
    if (answers.length > 0) {
      items.push({
        layerId: session.layerId,
        repoName: session.repoName,
        answers,
      });
    }
  }
  return items;
}

export function hasAnyRecommendedOption(sessions: readonly RepoChatSession[]): boolean {
  return sessions.some((s) =>
    pendingQuestionsFor(s).some((q) => q.options.some((opt) => Boolean(opt.recommended))),
  );
}

export function roleLabel(session: RepoChatSession): string {
  const raw = (session.role || '').trim();
  const mapped = ROLE_LABELS[raw.toLowerCase()] ?? (raw || 'Repo');
  if (session.readOnly) {
    return mapped.toLowerCase().includes('read-only') ? mapped : `${mapped} · Read-Only`;
  }
  return mapped;
}

export function repoChipAriaLabel(session: RepoChatSession): string {
  const parts: string[] = [session.repoName, roleLabel(session)];
  if (session.status === 'RUNNING') {
    parts.push('läuft');
  } else if (session.status === 'ERROR') {
    parts.push('Fehler');
  }
  const qCount = pendingQuestionsFor(session).length;
  if (qCount > 0 && session.status !== 'RUNNING') {
    parts.push(qCount === 1 ? '1 offene Rückfrage' : `${qCount} offene Rückfragen`);
  }
  if (session.messages.length > 0) {
    parts.push(
      session.messages.length === 1
        ? '1 Nachricht'
        : `${session.messages.length} Nachrichten`,
    );
  }
  return parts.join(', ');
}

export function statusBadge(status: RepoChatSession['status']): ZBadgeStatus {
  switch (status) {
    case 'RUNNING':
      return 'info';
    case 'ERROR':
      return 'danger';
    default:
      return 'neutral';
  }
}

export function toolStatusBadge(status?: string): ZBadgeStatus {
  const s = (status || '').toLowerCase();
  if (s === 'ok' || s === 'done' || s === 'success' || s === 'completed') return 'success';
  if (s === 'error' || s === 'failed') return 'danger';
  if (s === 'running' || s === 'pending') return 'info';
  return 'neutral';
}

export function shortSessionId(id: string): string {
  const clean = id.trim();
  return clean.length > 10 ? `${clean.slice(0, 10)}…` : clean;
}

export function toolCallSummary(calls: RepoChatToolCall[]): string {
  const names = Array.from(new Set(calls.map((c) => c.name).filter(Boolean)));
  if (names.length <= 3) return names.join(', ');
  return `${names.slice(0, 3).join(', ')} +${names.length - 3}`;
}

export function isStreamingMessage(
  session: RepoChatSession,
  msg: RepoChatMessage,
  isLast: boolean,
): boolean {
  if (session.status !== 'RUNNING' || msg.role !== 'assistant') return false;
  if (session.activeMessageId) {
    return msg.id === session.activeMessageId;
  }
  return isLast;
}

export function hasMessageFooter(msg: RepoChatMessage): boolean {
  return (
    msg.role === 'assistant' &&
    ((msg.durationSec !== undefined && msg.durationSec > 0) ||
      (msg.tokens !== undefined && msg.tokens > 0) ||
      (msg.costUsd !== undefined && msg.costUsd > 0))
  );
}

export function truncateText(value: string, maxLen: number): string {
  const clean = (value || '').trim();
  if (clean.length <= maxLen) return clean;
  return `${clean.slice(0, Math.max(1, maxLen - 1))}…`;
}

export function formatTokens(n: number): string {
  return NUMBER_FORMATTER.format(Math.round(n));
}

export function formatCost(usd: number): string {
  return `$${COST_FORMATTER.format(usd)}`;
}

export function formatDuration(sec: number): string {
  if (sec < 60) {
    return `${sec.toFixed(sec < 10 ? 1 : 0).replace('.', ',')} s`;
  }
  const mins = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  return `${mins}m ${rem}s`;
}

export function formatTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString('de-DE', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}
