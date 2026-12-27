// --- v1.16.0: Multi-Repo Chats ---

export interface RepoChatToolCall {
  name: string;
  detail?: string;
  status?: string;
  timestamp: string;
}

// --- v1.17.0: Interactive Repo-Chat Questions & Answers ---

export interface RepoChatQuestionOption {
  id: string;
  label: string;
  description?: string;
  recommended?: boolean;
}

export interface RepoChatQuestion {
  id: string;
  header?: string;
  question: string;
  multiSelect?: boolean;
  source: 'tool' | 'markdown' | string;
  options: RepoChatQuestionOption[];
  answered?: boolean;
  answerText?: string;
}

export interface RepoChatQuestionAnswer {
  questionId: string;
  question?: string;
  selectedLabels?: string[];
  customText?: string;
}

export interface RepoChatMessage {
  id: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  toolCalls?: RepoChatToolCall[];
  questions?: RepoChatQuestion[];
  provider?: string;
  model?: string;
  tokens?: number;
  costUsd?: number;
  durationSec?: number;
  error?: string;
  createdAt: string;
}

export interface RepoChatSession {
  id: string;
  workspaceId: string;
  layerId: string;
  repoName: string;
  repoPath: string;
  role: string;
  readOnly?: boolean;
  provider: string;
  model?: string;
  effort?: string;
  providerSessionId?: string;
  status: 'IDLE' | 'RUNNING' | 'ERROR';
  activeMessageId?: string;
  lastError?: string;
  messages: RepoChatMessage[];
  pendingQuestions?: RepoChatQuestion[];
  totalTokens?: number;
  totalCostUsd?: number;
  resumeCommand: string;
  updatedAt: string;
  createdAt: string;
}

export interface RepoChatTerminalResult {
  layerId: string;
  repoName: string;
  repoPath: string;
  provider: string;
  providerSessionId?: string;
  command: string;
  launched: boolean;
  terminal?: string;
  error?: string;
}
