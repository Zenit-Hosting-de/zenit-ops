import { Routes } from '@angular/router';

export const routes: Routes = [
  {
    path: '',
    redirectTo: 'mission-control',
    pathMatch: 'full',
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
    path: 'providers',
    loadComponent: () =>
      import('./features/providers/providers.component').then((m) => m.ProvidersComponent),
  },
  {
    path: '**',
    redirectTo: 'mission-control',
  },
];
