import { describe, expect, it } from 'vitest';
import type {
  BusEvent,
  RepoChatMessage,
  RepoChatQuestion,
  RepoChatSession,
} from '../../core/models';
import {
  type QuestionDraft,
  answeredQuestionsFor,
  appendDeltaToSessions,
  appendToolCallToSessions,
  buildLayerAnswers,
  buildPreparedBatchItems,
  clearQuestionDraftsForLayer,
  formatCost,
  formatDuration,
  formatTime,
  formatTokens,
  getQuestionDraft,
  hasAnyRecommendedOption,
  hasMessageFooter,
  hasQuestionDraft,
  isOptionSelected,
  isStreamingMessage,
  mergeServerSessionsInList,
  mergeSingleSession,
  normalizeQuestions,
  normalizeSession,
  pendingQuestionsFor,
  questionDraftKey,
  questionSourceLabel,
  reduceRepoChatEvent,
  repoChipAriaLabel,
  roleLabel,
  selectRecommendedDrafts,
  setQuestionCustomTextDraft,
  shortSessionId,
  statusBadge,
  toggleQuestionOptionDraft,
  toolCallSummary,
  toolStatusBadge,
  truncateText,
  upsertSessionInList,
  upsertSessionsInList,
} from './repo-chats-stream.util';

function makeQuestion(overrides: Partial<RepoChatQuestion> = {}): RepoChatQuestion {
  return {
    id: 'q1',
    header: 'API',
    question: 'Which format should be used?',
    source: 'tool',
    options: [
      { id: 'o1', label: 'JSON', description: 'Standard REST payload', recommended: true },
      { id: 'o2', label: 'YAML' },
    ],
    ...overrides,
  };
}

function makeMessage(overrides: Partial<RepoChatMessage> = {}): RepoChatMessage {
  return {
    id: 'm1',
    role: 'assistant',
    content: 'Hello',
    createdAt: '2026-12-27T10:00:00.000Z',
    ...overrides,
  };
}

function makeSession(overrides: Partial<RepoChatSession> = {}): RepoChatSession {
  return {
    id: 'sess-1',
    workspaceId: 'ws-1',
    layerId: 'backend',
    repoName: 'zenit-api',
    repoPath: '/repos/zenit-api',
    role: 'backend',
    provider: 'claude',
    status: 'IDLE',
    messages: [],
    pendingQuestions: [],
    resumeCommand: 'claude --resume abc',
    updatedAt: '2026-12-27T10:00:00.000Z',
    createdAt: '2026-12-27T09:55:00.000Z',
    ...overrides,
  };
}

function makeEvent(overrides: Partial<BusEvent> = {}): BusEvent {
  return {
    id: 'ev-1',
    timestamp: '2026-12-27T10:01:00.000Z',
    workspaceId: 'ws-1',
    provider: 'claude',
    agentName: 'backend',
    type: 'chat',
    message: '',
    data: { repoChat: true },
    ...overrides,
  };
}

describe('repo-chats-stream.util', () => {
  describe('normalization', () => {
    it('fills missing question and option ids and handles invalid inputs', () => {
      expect(normalizeQuestions(undefined)).toEqual([]);
      expect(normalizeQuestions(null)).toEqual([]);

      const normalized = normalizeQuestions([
        {
          id: '  ',
          question: 'Pick one',
          source: 'tool',
          options: [
            { id: '', label: 'A' },
            { id: 'custom-opt', label: 'B' },
          ],
        },
        {
          id: 'q-explicit',
          question: 'Freeform',
          source: 'markdown',
          options: undefined as unknown as [],
        },
      ]);

      expect(normalized[0].id).toBe('q-0');
      expect(normalized[0].options[0].id).toBe('opt-0-0');
      expect(normalized[0].options[1].id).toBe('custom-opt');
      expect(normalized[1].id).toBe('q-explicit');
      expect(normalized[1].options).toEqual([]);
    });

    it('normalizes session arrays, message questions, and resumeCommand', () => {
      const raw = makeSession({
        messages: [
          makeMessage({
            questions: [makeQuestion({ id: ' ' })],
          }),
          makeMessage({ id: 'm2' }),
        ],
        pendingQuestions: [makeQuestion({ id: '' })],
        resumeCommand: undefined as unknown as string,
      });

      const normalized = normalizeSession(raw);
      expect(normalized.resumeCommand).toBe('');
      expect(normalized.pendingQuestions?.[0].id).toBe('q-0');
      expect(normalized.messages[0].questions?.[0].id).toBe('q-0');
      expect(normalized.messages[1].questions).toBeUndefined();
    });
  });

  describe('merging and upserting sessions', () => {
    it('preserves longer streamed content and tool calls for matching active RUNNING message', () => {
      const cur = makeSession({
        status: 'RUNNING',
        activeMessageId: 'm-live',
        messages: [
          makeMessage({
            id: 'm-live',
            content: 'Hello world streaming more text',
            toolCalls: [
              { name: 'read_file', timestamp: '2026-12-27T10:00:01Z' },
              { name: 'rg', timestamp: '2026-12-27T10:00:02Z' },
            ],
          }),
        ],
      });
      const inc = makeSession({
        status: 'RUNNING',
        activeMessageId: 'm-live',
        messages: [
          makeMessage({
            id: 'm-live',
            content: 'Hello',
            toolCalls: [{ name: 'read_file', timestamp: '2026-12-27T10:00:01Z' }],
          }),
        ],
      });

      const merged = mergeSingleSession(cur, inc);
      expect(merged.messages[0].content).toBe('Hello world streaming more text');
      expect(merged.messages[0].toolCalls).toHaveLength(2);
    });

    it('keeps newer completed state when a stale RUNNING HTTP response arrives late', () => {
      const cur = makeSession({
        status: 'IDLE',
        updatedAt: '2026-12-27T10:05:00.000Z',
        messages: [makeMessage({ id: 'm1' }), makeMessage({ id: 'm2' })],
      });
      const stale = makeSession({
        status: 'RUNNING',
        updatedAt: '2026-12-27T10:04:00.000Z',
        messages: [makeMessage({ id: 'm1' })],
      });

      expect(mergeSingleSession(cur, stale)).toBe(cur);
    });

    it('upserts single and multiple sessions and merges server lists', () => {
      const s1 = makeSession({ layerId: 'backend', status: 'RUNNING', activeMessageId: 'm1', messages: [makeMessage({ id: 'm1', content: 'longer' })] });
      const s2 = makeSession({ layerId: 'frontend', repoName: 'zenit-web', role: 'frontend' });

      const added = upsertSessionInList([s1], s2);
      expect(added).toHaveLength(2);

      const nonAuth = upsertSessionInList(
        [s1],
        makeSession({ layerId: 'backend', status: 'RUNNING', activeMessageId: 'm1', messages: [makeMessage({ id: 'm1', content: 'hi' })] }),
        false,
      );
      expect(nonAuth[0].messages[0].content).toBe('longer');

      const auth = upsertSessionInList(
        [s1],
        makeSession({ layerId: 'backend', status: 'IDLE', messages: [makeMessage({ id: 'm1', content: 'final' })] }),
        true,
      );
      expect(auth[0].messages[0].content).toBe('final');

      const batch = upsertSessionsInList(
        [s1],
        [
          makeSession({ layerId: 'backend', status: 'RUNNING', activeMessageId: 'm1', messages: [makeMessage({ id: 'm1', content: 's' })] }),
          s2,
        ],
        false,
      );
      expect(batch).toHaveLength(2);
      expect(batch[0].messages[0].content).toBe('longer');

      const serverMerged = mergeServerSessionsInList([s1, s2], [s2]);
      expect(serverMerged).toHaveLength(1);
      expect(serverMerged[0].layerId).toBe('frontend');
    });
  });

  describe('appendDeltaToSessions and appendToolCallToSessions', () => {
    it('creates a live assistant message on first delta and appends subsequent chunks', () => {
      const initial = [makeSession({ layerId: 'backend', messages: [] }), makeSession({ layerId: 'frontend' })];
      const ev1 = makeEvent({ id: 'ev-10', timestamp: '2026-12-27T10:01:00.000Z' });
      const afterFirst = appendDeltaToSessions(
        initial,
        'backend',
        'Part 1 ',
        undefined,
        '',
        'ps-123',
        'claude --resume ps-123',
        ev1,
      );

      expect(afterFirst[0].status).toBe('RUNNING');
      expect(afterFirst[0].activeMessageId).toBe('live-ev-10');
      expect(afterFirst[0].providerSessionId).toBe('ps-123');
      expect(afterFirst[0].resumeCommand).toBe('claude --resume ps-123');
      expect(afterFirst[0].messages[0].content).toBe('Part 1 ');
      expect(afterFirst[1]).toBe(initial[1]);

      const afterSecond = appendDeltaToSessions(
        afterFirst,
        'backend',
        'Part 2',
        undefined,
        'live-ev-10',
        '',
        '',
        makeEvent({ id: 'ev-11' }),
      );
      expect(afterSecond[0].messages[0].content).toBe('Part 1 Part 2');

      const afterFull = appendDeltaToSessions(
        afterSecond,
        'backend',
        'ignored',
        'Part 1 Part 2 Part 3',
        'live-ev-10',
        '',
        '',
        makeEvent({ id: 'ev-12' }),
      );
      expect(afterFull[0].messages[0].content).toBe('Part 1 Part 2 Part 3');

      const afterShorterFull = appendDeltaToSessions(
        afterFull,
        'backend',
        '!',
        'short',
        'live-ev-10',
        '',
        '',
        makeEvent({ id: 'ev-13' }),
      );
      expect(afterShorterFull[0].messages[0].content).toBe('Part 1 Part 2 Part 3!');
    });

    it('creates a message for tool calls and deduplicates identical entries', () => {
      const initial = [makeSession({ layerId: 'backend', messages: [] })];
      const tc = { name: 'read_file', detail: 'main.go', status: 'ok', timestamp: '2026-12-27T10:01:00Z' };
      const ev = makeEvent({ id: 'ev-t1' });

      const first = appendToolCallToSessions(initial, 'backend', tc, '', ev);
      expect(first[0].status).toBe('RUNNING');
      expect(first[0].messages[0].toolCalls).toEqual([tc]);

      const dup = appendToolCallToSessions(first, 'backend', tc, '', ev);
      expect(dup[0]).toBe(first[0]);

      const tc2 = { name: 'edit_file', detail: 'main.go', status: 'ok', timestamp: '2026-12-27T10:01:05Z' };
      const second = appendToolCallToSessions(first, 'backend', tc2, '', ev);
      expect(second[0].messages[0].toolCalls).toHaveLength(2);
    });
  });

  describe('reduceRepoChatEvent', () => {
    it('handles questions events with session, raw array, or reload fallback', () => {
      const base = [makeSession({ layerId: 'backend' })];
      const withSession = reduceRepoChatEvent(
        base,
        makeEvent({
          data: {
            repoChat: true,
            kind: 'questions',
            session: makeSession({ layerId: 'backend', pendingQuestions: [makeQuestion()] }),
          },
        }),
      );
      expect(withSession.sessions[0].pendingQuestions).toHaveLength(1);
      expect(withSession.scrollLayerId).toBe('backend');
      expect(withSession.scrollForce).toBe(true);

      const withRaw = reduceRepoChatEvent(
        base,
        makeEvent({
          data: {
            repoChat: true,
            kind: 'questions',
            layerId: 'backend',
            questions: [makeQuestion({ id: '' })],
          },
        }),
      );
      expect(withRaw.sessions[0].pendingQuestions?.[0].id).toBe('q-0');
      expect(withRaw.scrollForce).toBe(true);

      const fallback = reduceRepoChatEvent(
        base,
        makeEvent({ data: { repoChat: true, kind: 'questions' } }),
      );
      expect(fallback.reload).toBe(true);
    });

    it('handles lifecycle events including reset drafts and done question force-scroll', () => {
      const base = [makeSession({ layerId: 'backend', status: 'RUNNING' })];

      const reset = reduceRepoChatEvent(
        base,
        makeEvent({
          data: {
            repoChat: true,
            kind: 'reset',
            layerId: 'backend',
            session: makeSession({ layerId: 'backend', status: 'IDLE' }),
          },
        }),
      );
      expect(reset.clearDraftsLayerId).toBe('backend');
      expect(reset.sessions[0].status).toBe('IDLE');

      const doneWithQuestions = reduceRepoChatEvent(
        base,
        makeEvent({
          data: {
            repoChat: true,
            kind: 'done',
            session: makeSession({
              layerId: 'backend',
              status: 'IDLE',
              pendingQuestions: [makeQuestion()],
            }),
          },
        }),
      );
      expect(doneWithQuestions.scrollForce).toBe(true);
      expect(doneWithQuestions.scrollLayerId).toBe('backend');

      const doneWithoutSession = reduceRepoChatEvent(
        base,
        makeEvent({ data: { repoChat: true, kind: 'done', layerId: 'backend' } }),
      );
      expect(doneWithoutSession.reload).toBe(true);
    });

    it('handles delta and tool events and ignores empty deltas', () => {
      const base = [makeSession({ layerId: 'backend' })];

      const emptyDelta = reduceRepoChatEvent(
        base,
        makeEvent({ data: { repoChat: true, kind: 'delta', layerId: 'backend' }, message: '' }),
      );
      expect(emptyDelta.sessions).toBe(base);
      expect(emptyDelta.scrollLayerId).toBeUndefined();

      const deltaFromMsg = reduceRepoChatEvent(
        base,
        makeEvent({
          id: 'ev-d1',
          message: 'streaming chunk',
          data: { repoChat: true, kind: 'delta', layerId: 'backend' },
        }),
      );
      expect(deltaFromMsg.sessions[0].messages[0].content).toBe('streaming chunk');
      expect(deltaFromMsg.scrollLayerId).toBe('backend');
      expect(deltaFromMsg.scrollForce).toBe(false);

      const toolEv = reduceRepoChatEvent(
        base,
        makeEvent({
          id: 'ev-t2',
          message: 'fallback detail',
          data: {
            repoChat: true,
            kind: 'tool',
            layerId: 'backend',
            tool: 'run_tests',
            status: 'completed',
          },
        }),
      );
      expect(toolEv.sessions[0].messages[0].toolCalls?.[0]).toMatchObject({
        name: 'run_tests',
        detail: 'fallback detail',
        status: 'completed',
      });
    });
  });

  describe('question drafts and answer builders', () => {
    it('supports single-select, multi-select, custom text, and cleanup', () => {
      const singleQ = makeQuestion({ id: 'q1', multiSelect: false });
      const multiQ = makeQuestion({ id: 'q2', multiSelect: true });
      const optA = singleQ.options[0];
      const optB = singleQ.options[1];

      let drafts: Record<string, QuestionDraft> = {};
      expect(getQuestionDraft(drafts, 'backend', 'q1')).toEqual({
        selectedLabels: [],
        customText: '',
      });

      drafts = toggleQuestionOptionDraft(drafts, 'backend', singleQ, optA);
      expect(isOptionSelected(drafts, 'backend', 'q1', 'JSON')).toBe(true);
      expect(hasQuestionDraft(drafts, 'backend', 'q1')).toBe(true);

      // Switching single-select option replaces previous choice.
      drafts = toggleQuestionOptionDraft(drafts, 'backend', singleQ, optB);
      expect(isOptionSelected(drafts, 'backend', 'q1', 'JSON')).toBe(false);
      expect(isOptionSelected(drafts, 'backend', 'q1', 'YAML')).toBe(true);

      // Clicking selected single-select option again removes empty draft entry.
      drafts = toggleQuestionOptionDraft(drafts, 'backend', singleQ, optB);
      expect(questionDraftKey('backend', 'q1') in drafts).toBe(false);

      // Multi-select keeps multiple choices.
      drafts = toggleQuestionOptionDraft(drafts, 'backend', multiQ, optA);
      drafts = toggleQuestionOptionDraft(drafts, 'backend', multiQ, optB);
      expect(getQuestionDraft(drafts, 'backend', 'q2').selectedLabels).toEqual(['JSON', 'YAML']);

      drafts = toggleQuestionOptionDraft(drafts, 'backend', multiQ, optA);
      expect(getQuestionDraft(drafts, 'backend', 'q2').selectedLabels).toEqual(['YAML']);

      // Custom text updates and cleans up when cleared.
      drafts = setQuestionCustomTextDraft(drafts, 'backend', 'q3', 'Use Protobuf');
      expect(hasQuestionDraft(drafts, 'backend', 'q3')).toBe(true);
      drafts = setQuestionCustomTextDraft(drafts, 'backend', 'q3', '');
      expect(questionDraftKey('backend', 'q3') in drafts).toBe(false);

      // Clearing one layer leaves other layers untouched.
      drafts = setQuestionCustomTextDraft(drafts, 'frontend', 'q1', 'Keep me');
      const cleared = clearQuestionDraftsForLayer(drafts, 'backend');
      expect(questionDraftKey('backend', 'q2') in cleared).toBe(false);
      expect(getQuestionDraft(cleared, 'frontend', 'q1').customText).toBe('Keep me');
    });

    it('selects recommended options and builds single/batch payloads', () => {
      const s1 = makeSession({
        layerId: 'backend',
        repoName: 'api',
        pendingQuestions: [
          makeQuestion({
            id: 'q1',
            multiSelect: false,
            options: [
              { id: 'o1', label: 'Opt A', recommended: true },
              { id: 'o2', label: 'Opt B', recommended: true },
            ],
          }),
          makeQuestion({ id: 'q-done', answered: true }),
        ],
      });
      const s2 = makeSession({
        layerId: 'frontend',
        repoName: 'web',
        pendingQuestions: [
          makeQuestion({
            id: 'q2',
            multiSelect: true,
            options: [
              { id: 'o1', label: 'Signal', recommended: true },
              { id: 'o2', label: 'OnPush', recommended: true },
              { id: 'o3', label: 'Legacy' },
            ],
          }),
        ],
      });

      expect(hasAnyRecommendedOption([s1, s2])).toBe(true);
      expect(pendingQuestionsFor(s1)).toHaveLength(1);

      const drafts = selectRecommendedDrafts({}, [s1, s2]);
      expect(buildLayerAnswers(drafts, s1)).toEqual([
        {
          questionId: 'q1',
          question: 'Which format should be used?',
          selectedLabels: ['Opt A'],
        },
      ]);
      expect(buildLayerAnswers(drafts, s2)).toEqual([
        {
          questionId: 'q2',
          question: 'Which format should be used?',
          selectedLabels: ['Signal', 'OnPush'],
        },
      ]);

      const batch = buildPreparedBatchItems(drafts, [s1, s2], { backend: true });
      expect(batch).toHaveLength(1);
      expect(batch[0].layerId).toBe('frontend');
    });
  });

  describe('presentation and formatting helpers', () => {
    it('formats roles, aria labels, badges, summaries, and streaming predicates', () => {
      const ro = makeSession({
        role: 'orchestrator',
        readOnly: true,
        status: 'ERROR',
        messages: [makeMessage()],
      });
      expect(roleLabel(ro)).toBe('Steuerer · Read-Only');
      expect(repoChipAriaLabel(ro)).toBe('zenit-api, Steuerer · Read-Only, Fehler, 1 Nachricht');

      const withQ = makeSession({
        role: 'frontend',
        pendingQuestions: [makeQuestion()],
      });
      expect(repoChipAriaLabel(withQ)).toBe('zenit-api, Frontend, 1 offene Rückfrage');

      expect(questionSourceLabel('tool')).toBe('Interaktiv');
      expect(questionSourceLabel('markdown')).toBe('Erkannt');
      expect(questionSourceLabel('custom')).toBe('custom');

      expect(statusBadge('RUNNING')).toBe('info');
      expect(statusBadge('ERROR')).toBe('danger');
      expect(statusBadge('IDLE')).toBe('neutral');

      expect(toolStatusBadge('completed')).toBe('success');
      expect(toolStatusBadge('failed')).toBe('danger');
      expect(toolStatusBadge('pending')).toBe('info');
      expect(toolStatusBadge('other')).toBe('neutral');

      expect(shortSessionId('1234567890abcdef')).toBe('1234567890…');
      expect(shortSessionId('short')).toBe('short');

      expect(
        toolCallSummary([
          { name: 'a', timestamp: '' },
          { name: 'a', timestamp: '' },
          { name: 'b', timestamp: '' },
          { name: 'c', timestamp: '' },
          { name: 'd', timestamp: '' },
        ]),
      ).toBe('a, b, c +1');

      const msg = makeMessage({
        id: 'active-msg',
        tokens: 1200,
        questions: [makeQuestion({ id: 'q1', answered: true }), makeQuestion({ id: 'q2', answered: false })],
      });
      expect(answeredQuestionsFor(msg)).toHaveLength(1);
      expect(hasMessageFooter(msg)).toBe(true);
      expect(hasMessageFooter(makeMessage({ role: 'user', tokens: 500 }))).toBe(false);

      const running = makeSession({ status: 'RUNNING', activeMessageId: 'active-msg' });
      expect(isStreamingMessage(running, msg, false)).toBe(true);
      expect(isStreamingMessage(running, makeMessage({ id: 'other' }), true)).toBe(false);
      expect(isStreamingMessage(makeSession({ status: 'RUNNING' }), msg, true)).toBe(true);
    });

    it('formats text, numbers, cost, durations, and timestamps', () => {
      expect(truncateText('abcdef', 10)).toBe('abcdef');
      expect(truncateText('abcdefghi', 5)).toBe('abcd…');
      expect(formatTokens(1234.6)).toBe('1.235');
      expect(formatCost(1.5)).toBe('$1,50');
      expect(formatDuration(3.44)).toBe('3,4 s');
      expect(formatDuration(18)).toBe('18 s');
      expect(formatDuration(125)).toBe('2m 5s');
      expect(formatTime('')).toBe('');
      expect(formatTime('not-a-date')).toBe('');
      expect(formatTime('2026-12-27T10:15:30.000Z')).toMatch(/\d{2}:\d{2}:\d{2}/);
    });
  });
});
