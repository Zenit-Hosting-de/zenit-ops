import { Routes } from '@angular/router';

export const routes: Routes = [
  {
    path: '',
    redirectTo: 'cockpit',
    pathMatch: 'full',
  },
  {
    path: 'cockpit',
    title: 'Projekt-Cockpit',
    loadComponent: () =>
      import('./features/cockpit/cockpit.component').then(
        (m) => m.CockpitComponent,
      ),
  },
  {
    path: 'goals',
    title: 'Goals & Autopilot — Zenit Ops',
    loadComponent: () =>
      import('./features/goals/goals.component').then((m) => m.GoalsComponent),
  },
  {
    path: 'chats',
    title: 'Repo-Chats',
    loadComponent: () =>
      import('./features/repo-chats/repo-chats.component').then(
        (m) => m.RepoChatsComponent,
      ),
  },
  {
    path: 'repo-chats',
    redirectTo: 'chats',
    pathMatch: 'full',
  },
  {
    path: 'mission-control',
    title: 'Mission Control',
    loadComponent: () =>
      import('./features/mission-control/mission-control.component').then(
        (m) => m.MissionControlComponent,
      ),
  },
  {
    path: 'setup',
    title: 'Projekt-Assistent',
    loadComponent: () =>
      import('./features/onboarding/project-wizard.component').then(
        (m) => m.ProjectWizardComponent,
      ),
  },
  {
    path: 'pipelines',
    title: 'Pipelines',
    loadComponent: () =>
      import('./features/pipelines/pipelines.component').then(
        (m) => m.PipelinesComponent,
      ),
  },
  {
    path: 'tasks',
    title: 'Task-Board',
    loadComponent: () =>
      import('./features/tasks/tasks.component').then((m) => m.TasksComponent),
  },
  {
    path: 'memory',
    title: 'Langzeit-Speicher',
    loadComponent: () =>
      import('./features/memory/memory.component').then((m) => m.MemoryComponent),
  },
  {
    path: 'code',
    title: 'Code-Explorer',
    loadComponent: () =>
      import('./features/code-explorer/code-explorer.component').then(
        (m) => m.CodeExplorerComponent,
      ),
  },
  {
    path: 'graph',
    title: 'Graph & API-Map',
    loadComponent: () =>
      import('./features/graph/graph.component').then((m) => m.GraphComponent),
  },
  {
    path: 'automations',
    title: 'Automationen',
    loadComponent: () =>
      import('./features/automations/automations.component').then(
        (m) => m.AutomationsComponent,
      ),
  },
  {
    path: 'self-dev',
    title: 'Self-Improvement Studio',
    loadComponent: () =>
      import('./features/self-dev/self-dev.component').then(
        (m) => m.SelfDevComponent,
      ),
  },
  {
    path: 'self-improve',
    redirectTo: 'self-dev',
    pathMatch: 'full',
  },
  {
    path: 'browser',
    title: 'Browser & QA',
    loadComponent: () =>
      import('./features/browser/browser.component').then(
        (m) => m.BrowserComponent,
      ),
  },
  {
    path: 'env-setup',
    title: 'KI-Umgebung & MCPs',
    loadComponent: () =>
      import('./features/env-setup/env-setup.component').then(
        (m) => m.EnvSetupComponent,
      ),
  },
  {
    path: 'rules',
    title: 'Regeln & Policies',
    loadComponent: () =>
      import('./features/rules/rules.component').then(
        (m) => m.RulesComponent,
      ),
  },
  {
    path: 'telemetry',
    title: 'Tokens & Kosten',
    loadComponent: () =>
      import('./features/telemetry/telemetry.component').then((m) => m.TelemetryComponent),
  },
  {
    path: 'repos',
    title: 'Workspaces & Repos',
    loadComponent: () =>
      import('./features/repos/repos.component').then((m) => m.ReposComponent),
  },
  {
    path: 'git-forge',
    title: 'GitHub & GitLab',
    loadComponent: () =>
      import('./features/git-forge/git-forge.component').then(
        (m) => m.GitForgeComponent,
      ),
  },
  {
    path: 'git-client',
    title: 'Git Studio',
    loadComponent: () =>
      import('./features/git-client/git-client.component').then(
        (m) => m.GitClientComponent,
      ),
  },
  {
    path: 'git-studio',
    redirectTo: 'git-client',
    pathMatch: 'full',
  },
  {
    path: 'releases',
    title: 'Releases',
    loadComponent: () =>
      import('./features/releases/releases.component').then((m) => m.ReleasesComponent),
  },
  {
    path: 'environments',
    title: 'Environments & DB — Zenit Ops',
    loadComponent: () =>
      import('./features/environments/environments.component').then(
        (m) => m.EnvironmentsComponent,
      ),
  },
  {
    path: 'kubernetes',
    title: 'Kubernetes',
    loadComponent: () =>
      import('./features/kubernetes/kubernetes.component').then((m) => m.KubernetesComponent),
  },
  {
    path: 'ssh',
    title: 'SSH & Keys',
    loadComponent: () =>
      import('./features/ssh/ssh.component').then((m) => m.SshComponent),
  },
  {
    path: 'services',
    title: 'Services, Docker & .env',
    loadComponent: () =>
      import('./features/services/services.component').then((m) => m.ServicesComponent),
  },
  {
    path: 'worktrees',
    title: 'Git Worktrees',
    loadComponent: () =>
      import('./features/worktrees/worktrees.component').then((m) => m.WorktreesComponent),
  },
  {
    path: 'api-studio',
    title: 'API-Studio',
    loadComponent: () =>
      import('./features/api-studio/api-studio.component').then((m) => m.ApiStudioComponent),
  },
  {
    path: 'agents',
    title: 'Subagent-Studio',
    loadComponent: () =>
      import('./features/subagents/subagents.component').then(
        (m) => m.SubagentsComponent,
      ),
  },
  {
    path: 'subagents',
    redirectTo: 'agents',
    pathMatch: 'full',
  },
  {
    path: 'providers',
    title: 'Provider & System',
    loadComponent: () =>
      import('./features/providers/providers.component').then((m) => m.ProvidersComponent),
  },
  {
    path: '**',
    redirectTo: 'cockpit',
  },
];
