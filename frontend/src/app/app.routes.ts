import { Routes } from '@angular/router';

export const routes: Routes = [
  {
    path: '',
    redirectTo: 'cockpit',
    pathMatch: 'full',
  },
  {
    path: 'cockpit',
    loadComponent: () =>
      import('./features/cockpit/cockpit.component').then(
        (m) => m.CockpitComponent,
      ),
  },
  {
    path: 'mission-control',
    loadComponent: () =>
      import('./features/mission-control/mission-control.component').then(
        (m) => m.MissionControlComponent,
      ),
  },
  {
    path: 'setup',
    loadComponent: () =>
      import('./features/onboarding/project-wizard.component').then(
        (m) => m.ProjectWizardComponent,
      ),
  },
  {
    path: 'pipelines',
    loadComponent: () =>
      import('./features/pipelines/pipelines.component').then(
        (m) => m.PipelinesComponent,
      ),
  },
  {
    path: 'tasks',
    loadComponent: () =>
      import('./features/tasks/tasks.component').then((m) => m.TasksComponent),
  },
  {
    path: 'memory',
    loadComponent: () =>
      import('./features/memory/memory.component').then((m) => m.MemoryComponent),
  },
  {
    path: 'code',
    loadComponent: () =>
      import('./features/code-explorer/code-explorer.component').then(
        (m) => m.CodeExplorerComponent,
      ),
  },
  {
    path: 'graph',
    loadComponent: () =>
      import('./features/graph/graph.component').then((m) => m.GraphComponent),
  },
  {
    path: 'automations',
    loadComponent: () =>
      import('./features/automations/automations.component').then(
        (m) => m.AutomationsComponent,
      ),
  },
  {
    path: 'browser',
    loadComponent: () =>
      import('./features/browser/browser.component').then(
        (m) => m.BrowserComponent,
      ),
  },
  {
    path: 'env-setup',
    loadComponent: () =>
      import('./features/env-setup/env-setup.component').then(
        (m) => m.EnvSetupComponent,
      ),
  },
  {
    path: 'rules',
    loadComponent: () =>
      import('./features/rules/rules.component').then(
        (m) => m.RulesComponent,
      ),
  },
  {
    path: 'telemetry',
    loadComponent: () =>
      import('./features/telemetry/telemetry.component').then((m) => m.TelemetryComponent),
  },
  {
    path: 'repos',
    loadComponent: () =>
      import('./features/repos/repos.component').then((m) => m.ReposComponent),
  },
  {
    path: 'git-forge',
    loadComponent: () =>
      import('./features/git-forge/git-forge.component').then(
        (m) => m.GitForgeComponent,
      ),
  },
  {
    path: 'git-client',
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
    loadComponent: () =>
      import('./features/releases/releases.component').then((m) => m.ReleasesComponent),
  },
  {
    path: 'kubernetes',
    loadComponent: () =>
      import('./features/kubernetes/kubernetes.component').then((m) => m.KubernetesComponent),
  },
  {
    path: 'ssh',
    loadComponent: () =>
      import('./features/ssh/ssh.component').then((m) => m.SshComponent),
  },
  {
    path: 'services',
    loadComponent: () =>
      import('./features/services/services.component').then((m) => m.ServicesComponent),
  },
  {
    path: 'worktrees',
    loadComponent: () =>
      import('./features/worktrees/worktrees.component').then((m) => m.WorktreesComponent),
  },
  {
    path: 'api-studio',
    loadComponent: () =>
      import('./features/api-studio/api-studio.component').then((m) => m.ApiStudioComponent),
  },
  {
    path: 'agents',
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
    loadComponent: () =>
      import('./features/providers/providers.component').then((m) => m.ProvidersComponent),
  },
  {
    path: '**',
    redirectTo: 'cockpit',
  },
];
