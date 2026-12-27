import { HttpErrorResponse, provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { RepoChatsApiService } from './repo-chats-api.service';
import {
  RepoChatQuestionAnswer,
  RepoChatSession,
  RepoChatTerminalResult,
} from './repo-chats.models';

function buildSession(overrides: Partial<RepoChatSession> = {}): RepoChatSession {
  return {
    id: 'sess-1',
    workspaceId: 'ws-1',
    layerId: 'backend',
    repoName: 'zenit-ops',
    repoPath: '/srv/zenit-ops',
    role: 'backend',
    provider: 'claude',
    status: 'IDLE',
    messages: [],
    resumeCommand: 'claude --resume sess-1',
    updatedAt: '2026-12-27T12:00:00Z',
    createdAt: '2026-12-27T11:00:00Z',
    ...overrides,
  };
}

function buildTerminalResult(
  overrides: Partial<RepoChatTerminalResult> = {},
): RepoChatTerminalResult {
  return {
    layerId: 'backend',
    repoName: 'zenit-ops',
    repoPath: '/srv/zenit-ops',
    provider: 'claude',
    command: 'claude --resume sess-1',
    launched: true,
    ...overrides,
  };
}

describe('RepoChatsApiService', () => {
  let service: RepoChatsApiService;
  let httpMock: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [provideHttpClient(), provideHttpClientTesting()],
    });
    service = TestBed.inject(RepoChatsApiService);
    httpMock = TestBed.inject(HttpTestingController);
  });

  afterEach(() => {
    httpMock.verify();
  });

  describe('listRepoChats', () => {
    it('sends GET request without query params and returns sessions', async () => {
      const expected = {
        sessions: [
          buildSession({ id: 'sess-1', layerId: 'backend' }),
          buildSession({ id: 'sess-2', layerId: 'frontend', status: 'RUNNING' }),
        ],
      };

      const promise = service.listRepoChats('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.urlWithParams).toBe('/api/workspaces/ws-1/repo-chats');
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('URL-encodes workspace id', async () => {
      const promise = service.listRepoChats('ws main/1?a=b');

      const req = httpMock.expectOne('/api/workspaces/ws%20main%2F1%3Fa%3Db/repo-chats');
      expect(req.request.method).toBe('GET');
      expect(req.request.params.keys()).toEqual([]);
      req.flush({ sessions: [] });

      const result = await promise;
      expect(result).toEqual({ sessions: [] });
    });

    it('propagates HTTP errors as HttpErrorResponse', async () => {
      const promise = service.listRepoChats('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats');
      req.flush(
        { error: 'backend unavailable' },
        { status: 503, statusText: 'Service Unavailable' },
      );

      let caughtError: unknown;
      try {
        await promise;
      } catch (err: unknown) {
        caughtError = err;
      }

      expect(caughtError).toBeInstanceOf(HttpErrorResponse);
      if (caughtError instanceof HttpErrorResponse) {
        expect(caughtError.status).toBe(503);
        expect(caughtError.statusText).toBe('Service Unavailable');
        expect(caughtError.error).toEqual({ error: 'backend unavailable' });
      }
    });
  });

  describe('sendRepoChatMessage', () => {
    it('sends POST with minimal payload and returns sessions and startedLayers', async () => {
      const payload = { message: 'Run verification' };
      const expected = {
        sessions: [buildSession({ status: 'RUNNING' })],
        startedLayers: ['backend'],
      };

      const promise = service.sendRepoChatMessage('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/send');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('sends POST with full payload including optional fields', async () => {
      const payload = {
        layerIds: ['backend', 'frontend'],
        message: 'Refactor API client',
        provider: 'codex',
        model: 'gpt-5',
        effort: 'high',
        resetSession: true,
      };
      const expected = {
        sessions: [
          buildSession({ layerId: 'backend', status: 'RUNNING' }),
          buildSession({ id: 'sess-2', layerId: 'frontend', status: 'RUNNING' }),
        ],
        startedLayers: ['backend', 'frontend'],
      };

      const promise = service.sendRepoChatMessage('team/alpha 2', payload);

      const req = httpMock.expectOne('/api/workspaces/team%2Falpha%202/repo-chats/send');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('propagates HTTP 400 validation errors', async () => {
      const promise = service.sendRepoChatMessage('ws-1', { message: '' });

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/send');
      req.flush(
        { error: 'message is required' },
        { status: 400, statusText: 'Bad Request' },
      );

      let caughtError: unknown;
      try {
        await promise;
      } catch (err: unknown) {
        caughtError = err;
      }

      expect(caughtError).toBeInstanceOf(HttpErrorResponse);
      if (caughtError instanceof HttpErrorResponse) {
        expect(caughtError.status).toBe(400);
        expect(caughtError.error).toEqual({ error: 'message is required' });
      }
    });
  });

  describe('stopRepoChat', () => {
    it('sends POST with empty object body and returns updated session', async () => {
      const expected = { session: buildSession({ layerId: 'backend', status: 'IDLE' }) };

      const promise = service.stopRepoChat('ws-1', 'backend');

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/backend/stop');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('URL-encodes both workspace id and layer id', async () => {
      const expected = { session: buildSession({ layerId: 'layer/api 2?x=1' }) };

      const promise = service.stopRepoChat('ws/1 2', 'layer/api 2?x=1');

      const req = httpMock.expectOne(
        '/api/workspaces/ws%2F1%202/repo-chats/layer%2Fapi%202%3Fx%3D1/stop',
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });
  });

  describe('stopAllRepoChats', () => {
    it('sends POST with empty object body and returns stopped count and sessions', async () => {
      const expected = {
        stopped: 2,
        sessions: [
          buildSession({ id: 'sess-1', layerId: 'backend' }),
          buildSession({ id: 'sess-2', layerId: 'frontend' }),
        ],
      };

      const promise = service.stopAllRepoChats('ws-1');

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/stop-all');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('URL-encodes workspace id', async () => {
      const promise = service.stopAllRepoChats('ws/ops prod');

      const req = httpMock.expectOne('/api/workspaces/ws%2Fops%20prod/repo-chats/stop-all');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush({ stopped: 0, sessions: [] });

      const result = await promise;
      expect(result).toEqual({ stopped: 0, sessions: [] });
    });
  });

  describe('resetRepoChat', () => {
    it('sends POST with empty object body and returns reset session', async () => {
      const expected = { session: buildSession({ layerId: 'frontend', messages: [] }) };

      const promise = service.resetRepoChat('ws-1', 'frontend');

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/frontend/reset');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('URL-encodes both workspace id and layer id', async () => {
      const expected = { session: buildSession({ layerId: 'pkg/ui core' }) };

      const promise = service.resetRepoChat('ws alpha', 'pkg/ui core');

      const req = httpMock.expectOne(
        '/api/workspaces/ws%20alpha/repo-chats/pkg%2Fui%20core/reset',
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });
  });

  describe('openRepoChatTerminal', () => {
    it('sends POST with empty object body when body argument is omitted', async () => {
      const expected = buildTerminalResult({ terminal: 'kitty' });

      const promise = service.openRepoChatTerminal('ws-1', 'backend');

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/backend/open-terminal');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('sends POST with provider and model payload when provided', async () => {
      const payload = { provider: 'gemini', model: 'gemini-2.5-pro' };
      const expected = buildTerminalResult({
        provider: 'gemini',
        providerSessionId: 'gem-42',
        launched: true,
        terminal: 'wt',
      });

      const promise = service.openRepoChatTerminal('ws-1', 'backend', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/backend/open-terminal');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('URL-encodes both workspace id and layer id', async () => {
      const expected = buildTerminalResult({
        layerId: 'svc/db 1',
        launched: false,
        error: 'no terminal emulator available',
      });

      const promise = service.openRepoChatTerminal('ws/1', 'svc/db 1');

      const req = httpMock.expectOne(
        '/api/workspaces/ws%2F1/repo-chats/svc%2Fdb%201/open-terminal',
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });
  });

  describe('openRepoChatTerminals', () => {
    it('sends POST with empty payload and returns results and launchedCount', async () => {
      const expected = {
        results: [buildTerminalResult({ layerId: 'backend' })],
        launchedCount: 1,
      };

      const promise = service.openRepoChatTerminals('ws-1', {});

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/open-terminals');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual({});
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('sends POST with full payload and URL-encodes workspace id', async () => {
      const payload = {
        layerIds: ['backend', 'frontend'],
        provider: 'claude',
        model: 'claude-sonnet-4',
      };
      const expected = {
        results: [
          buildTerminalResult({ layerId: 'backend', launched: true }),
          buildTerminalResult({ layerId: 'frontend', launched: true }),
        ],
        launchedCount: 2,
      };

      const promise = service.openRepoChatTerminals('ws main/2', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%20main%2F2/repo-chats/open-terminals');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });
  });

  describe('answerRepoChatQuestions', () => {
    it('sends POST with minimal answers payload and returns updated session', async () => {
      const answers: RepoChatQuestionAnswer[] = [
        { questionId: 'q-1', selectedLabels: ['Option A'] },
      ];
      const payload = { answers };
      const expected = { session: buildSession({ status: 'RUNNING' }) };

      const promise = service.answerRepoChatQuestions('ws-1', 'backend', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/backend/answer');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('sends POST with full payload and URL-encodes workspace id and layer id', async () => {
      const answers: RepoChatQuestionAnswer[] = [
        {
          questionId: 'q-1',
          question: 'Which targets should be updated?',
          selectedLabels: ['API', 'Worker'],
        },
        {
          questionId: 'q-2',
          customText: 'Keep existing migrations untouched',
        },
      ];
      const payload = {
        answers,
        rawMessage: 'Proceed with API and Worker only.',
        provider: 'claude',
        model: 'claude-opus-4',
        effort: 'medium',
      };
      const expected = {
        session: buildSession({ layerId: 'layer/q 1', status: 'RUNNING' }),
      };

      const promise = service.answerRepoChatQuestions('ws/a b', 'layer/q 1', payload);

      const req = httpMock.expectOne(
        '/api/workspaces/ws%2Fa%20b/repo-chats/layer%2Fq%201/answer',
      );
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('propagates HTTP 409 conflict errors', async () => {
      const promise = service.answerRepoChatQuestions('ws-1', 'backend', {
        answers: [{ questionId: 'q-1', selectedLabels: ['Yes'] }],
      });

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/backend/answer');
      req.flush(
        { error: 'no pending questions' },
        { status: 409, statusText: 'Conflict' },
      );

      let caughtError: unknown;
      try {
        await promise;
      } catch (err: unknown) {
        caughtError = err;
      }

      expect(caughtError).toBeInstanceOf(HttpErrorResponse);
      if (caughtError instanceof HttpErrorResponse) {
        expect(caughtError.status).toBe(409);
        expect(caughtError.error).toEqual({ error: 'no pending questions' });
      }
    });
  });

  describe('answerRepoChatQuestionsBatch', () => {
    it('sends POST with minimal items payload and returns sessions and startedLayers', async () => {
      const payload = {
        items: [
          {
            layerId: 'backend',
            answers: [{ questionId: 'q-1', selectedLabels: ['Keep'] }],
          },
        ],
      };
      const expected = {
        sessions: [buildSession({ layerId: 'backend', status: 'RUNNING' })],
        startedLayers: ['backend'],
      };

      const promise = service.answerRepoChatQuestionsBatch('ws-1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws-1/repo-chats/answer-batch');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });

    it('sends POST with multiple items and optional fields, URL-encoding workspace id', async () => {
      const payload = {
        items: [
          {
            layerId: 'backend',
            answers: [
              { questionId: 'q-1', selectedLabels: ['PostgreSQL'] },
            ],
            rawMessage: 'Use existing pool settings',
          },
          {
            layerId: 'frontend',
            answers: [
              { questionId: 'q-2', customText: 'Use zenit-ui tokens only' },
            ],
          },
        ],
        provider: 'codex',
        model: 'gpt-5',
        effort: 'low',
      };
      const expected = {
        sessions: [
          buildSession({ id: 'sess-1', layerId: 'backend', status: 'RUNNING' }),
          buildSession({ id: 'sess-2', layerId: 'frontend', status: 'RUNNING' }),
        ],
        startedLayers: ['backend', 'frontend'],
      };

      const promise = service.answerRepoChatQuestionsBatch('ws/batch 1', payload);

      const req = httpMock.expectOne('/api/workspaces/ws%2Fbatch%201/repo-chats/answer-batch');
      expect(req.request.method).toBe('POST');
      expect(req.request.params.keys()).toEqual([]);
      expect(req.request.body).toEqual(payload);
      req.flush(expected);

      const result = await promise;
      expect(result).toEqual(expected);
    });
  });
});
