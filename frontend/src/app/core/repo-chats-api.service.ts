import { Injectable, inject } from '@angular/core';
import { HttpClient } from '@angular/common/http';
import { firstValueFrom } from 'rxjs';
import {
  RepoChatQuestionAnswer,
  RepoChatSession,
  RepoChatTerminalResult,
} from './repo-chats.models';

@Injectable({ providedIn: 'root' })
export class RepoChatsApiService {
  private readonly http = inject(HttpClient);

  private base(wsId: string): string {
    return `/api/workspaces/${encodeURIComponent(wsId)}/repo-chats`;
  }

  listRepoChats(wsId: string): Promise<{ sessions: RepoChatSession[] }> {
    return firstValueFrom(
      this.http.get<{ sessions: RepoChatSession[] }>(this.base(wsId)),
    );
  }

  sendRepoChatMessage(
    wsId: string,
    body: {
      layerIds?: string[];
      message: string;
      provider?: string;
      model?: string;
      effort?: string;
      resetSession?: boolean;
    },
  ): Promise<{ sessions: RepoChatSession[]; startedLayers: string[] }> {
    return firstValueFrom(
      this.http.post<{ sessions: RepoChatSession[]; startedLayers: string[] }>(
        `${this.base(wsId)}/send`,
        body,
      ),
    );
  }

  stopRepoChat(wsId: string, layerId: string): Promise<{ session: RepoChatSession }> {
    return firstValueFrom(
      this.http.post<{ session: RepoChatSession }>(
        `${this.base(wsId)}/${encodeURIComponent(layerId)}/stop`,
        {},
      ),
    );
  }

  stopAllRepoChats(wsId: string): Promise<{ stopped: number; sessions: RepoChatSession[] }> {
    return firstValueFrom(
      this.http.post<{ stopped: number; sessions: RepoChatSession[] }>(
        `${this.base(wsId)}/stop-all`,
        {},
      ),
    );
  }

  resetRepoChat(wsId: string, layerId: string): Promise<{ session: RepoChatSession }> {
    return firstValueFrom(
      this.http.post<{ session: RepoChatSession }>(
        `${this.base(wsId)}/${encodeURIComponent(layerId)}/reset`,
        {},
      ),
    );
  }

  openRepoChatTerminal(
    wsId: string,
    layerId: string,
    body?: { provider?: string; model?: string },
  ): Promise<RepoChatTerminalResult> {
    return firstValueFrom(
      this.http.post<RepoChatTerminalResult>(
        `${this.base(wsId)}/${encodeURIComponent(layerId)}/open-terminal`,
        body ?? {},
      ),
    );
  }

  openRepoChatTerminals(
    wsId: string,
    body: { layerIds?: string[]; provider?: string; model?: string },
  ): Promise<{ results: RepoChatTerminalResult[]; launchedCount: number }> {
    return firstValueFrom(
      this.http.post<{ results: RepoChatTerminalResult[]; launchedCount: number }>(
        `${this.base(wsId)}/open-terminals`,
        body,
      ),
    );
  }

  answerRepoChatQuestions(
    wsId: string,
    layerId: string,
    body: {
      answers: RepoChatQuestionAnswer[];
      rawMessage?: string;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ session: RepoChatSession }> {
    return firstValueFrom(
      this.http.post<{ session: RepoChatSession }>(
        `${this.base(wsId)}/${encodeURIComponent(layerId)}/answer`,
        body,
      ),
    );
  }

  answerRepoChatQuestionsBatch(
    wsId: string,
    body: {
      items: Array<{
        layerId: string;
        answers: RepoChatQuestionAnswer[];
        rawMessage?: string;
      }>;
      provider?: string;
      model?: string;
      effort?: string;
    },
  ): Promise<{ sessions: RepoChatSession[]; startedLayers: string[] }> {
    return firstValueFrom(
      this.http.post<{ sessions: RepoChatSession[]; startedLayers: string[] }>(
        `${this.base(wsId)}/answer-batch`,
        body,
      ),
    );
  }
}
