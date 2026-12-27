import { describe, expect, it } from 'vitest';
import type { ForgeBranchesResponse, VersionBumpOptions } from '../../core/forge-sync.models';
import {
  authModeBadgeStatus,
  authModeLabel,
  authSourceLabel,
  authUsedBadgeStatus,
  authUsedLabel,
  branchOriginLabel,
  buildBranchRows,
  buildBumpButtons,
  buildReleaseTitle,
  bumpTypeBadgeStatus,
  countEnabledPipelineSteps,
  filterLabel,
  formatForgeDate,
  formatPipelineStatus,
  hostFromUrl,
  isCancelableStatus,
  isRunningStatus,
  looksLikePrerelease,
  mergeableBadgeStatus,
  mergeableLabel,
  operationLabel,
  parseLabelsCsv,
  pipelineBadgeStatus,
  preflightCheckStatus,
  preflightVerdictStatus,
  prFileStatusBadge,
  providerBadgeStatus,
  providerLabel,
  prPrefix,
  prReviewEventLabel,
  prStateBadgeStatus,
  shortSha,
  stepBadgeStatus,
  stepLabel,
  stepStatusLabel,
  truncateText,
} from './git-forge-ui.util';

describe('git-forge-ui.util', () => {
  describe('shared helpers', () => {
    it('re-exports shortSha from git-client-ui.util', () => {
      expect(shortSha(undefined)).toBe('');
      expect(shortSha('')).toBe('');
      expect(shortSha('abc1234')).toBe('abc1234');
      expect(shortSha('abc1234567890def')).toBe('abc1234');
    });

    it('formats provider labels with Git Forge fallback', () => {
      expect(providerLabel('github')).toBe('GitHub');
      expect(providerLabel('gitlab')).toBe('GitLab');
      expect(providerLabel(undefined)).toBe('Git Forge');
      expect(providerLabel(null)).toBe('Git Forge');
    });

    it('standardizes provider badge statuses (github -> info, gitlab -> warning)', () => {
      expect(providerBadgeStatus('github')).toBe('info');
      expect(providerBadgeStatus('gitlab')).toBe('warning');
      expect(providerBadgeStatus(undefined)).toBe('neutral');
      expect(providerBadgeStatus(null)).toBe('neutral');
    });

    it('formats ISO dates with de-DE locale and preserves invalid strings', () => {
      expect(formatForgeDate(undefined)).toBe('—');
      expect(formatForgeDate('')).toBe('—');
      expect(formatForgeDate('   ')).toBe('—');
      expect(formatForgeDate('not-a-date')).toBe('not-a-date');

      const iso = '2026-05-01T12:30:00.000Z';
      const expected = new Intl.DateTimeFormat('de-DE', {
        dateStyle: 'short',
        timeStyle: 'short',
      }).format(new Date(iso));
      expect(formatForgeDate(iso)).toBe(expected);
    });

    it('extracts host from valid URLs and falls back safely', () => {
      expect(hostFromUrl(undefined)).toBe('');
      expect(hostFromUrl('')).toBe('');
      expect(hostFromUrl('https://git.example.com:8443/group/repo')).toBe('git.example.com:8443');
      expect(hostFromUrl('https://github.com/org/repo')).toBe('github.com');
      expect(hostFromUrl('invalid-url')).toBe('invalid-url');
    });

    it('truncates text cleanly after trimming', () => {
      expect(truncateText('  kurz  ', 10)).toBe('kurz');
      expect(truncateText('hello world', 5)).toBe('hello…');
      expect(truncateText('hello world', 6)).toBe('hello…');
      expect(truncateText('hello world', 0)).toBe('');
      expect(truncateText('hello world', -3)).toBe('');
      expect(truncateText('exact', 5)).toBe('exact');
    });

    it('maps authUsed values to German display labels', () => {
      expect(authUsedLabel('pat-https')).toBe('PAT über HTTPS');
      expect(authUsedLabel('pat-https-override')).toBe('PAT-HTTPS (Override)');
      expect(authUsedLabel('ssh')).toBe('SSH');
      expect(authUsedLabel('anonymous')).toBe('Anonym');
      expect(authUsedLabel('custom-auth')).toBe('custom-auth');
      expect(authUsedLabel('')).toBe('Unbekannt');
      expect(authUsedLabel(undefined)).toBe('Unbekannt');
    });
  });

  describe('PR / Issue / Instance helpers', () => {
    it('returns provider-specific PR/MR prefixes', () => {
      expect(prPrefix({ provider: 'github' })).toBe('#');
      expect(prPrefix({ provider: 'gitlab' })).toBe('!');
    });

    it('maps PR states to badge statuses', () => {
      expect(prStateBadgeStatus('open')).toBe('success');
      expect(prStateBadgeStatus('OPEN')).toBe('success');
      expect(prStateBadgeStatus('merged')).toBe('info');
      expect(prStateBadgeStatus('closed')).toBe('neutral');
      expect(prStateBadgeStatus('')).toBe('neutral');
    });

    it('maps mergeable values to badge statuses and labels', () => {
      for (const value of ['mergeable', 'clean', 'true', 'can_be_merged', ' MERGEABLE ']) {
        expect(mergeableBadgeStatus(value)).toBe('success');
        expect(mergeableLabel(value)).toBe('Mergebar');
      }

      for (const value of ['conflicting', 'conflict', 'dirty', 'false', 'cannot_be_merged']) {
        expect(mergeableBadgeStatus(value)).toBe('danger');
        expect(mergeableLabel(value)).toBe('Konflikte');
      }

      expect(mergeableBadgeStatus('blocked')).toBe('danger');
      expect(mergeableLabel('blocked')).toBe('blocked');

      expect(mergeableBadgeStatus('checking')).toBe('warning');
      expect(mergeableLabel('checking')).toBe('Prüfung…');
      expect(mergeableBadgeStatus('unchecked')).toBe('warning');
      expect(mergeableLabel('unchecked')).toBe('Prüfung…');

      expect(mergeableBadgeStatus('unknown')).toBe('warning');
      expect(mergeableLabel('unknown')).toBe('unknown');
      expect(mergeableBadgeStatus('unstable')).toBe('warning');
      expect(mergeableLabel('unstable')).toBe('unstable');

      expect(mergeableBadgeStatus(undefined)).toBe('neutral');
      expect(mergeableLabel(undefined)).toBe('Unbekannt');
      expect(mergeableBadgeStatus('custom')).toBe('neutral');
      expect(mergeableLabel('custom')).toBe('custom');
    });

    it('maps PR file diff statuses to badge statuses', () => {
      expect(prFileStatusBadge('added')).toBe('success');
      expect(prFileStatusBadge('A')).toBe('success');
      expect(prFileStatusBadge('removed')).toBe('danger');
      expect(prFileStatusBadge('deleted')).toBe('danger');
      expect(prFileStatusBadge('D')).toBe('danger');
      expect(prFileStatusBadge('renamed')).toBe('warning');
      expect(prFileStatusBadge('R')).toBe('warning');
      expect(prFileStatusBadge('modified')).toBe('info');
      expect(prFileStatusBadge('M')).toBe('info');
    });

    it('formats review event, filter, and auth source labels', () => {
      expect(prReviewEventLabel('APPROVE')).toBe('Approve');
      expect(prReviewEventLabel('REQUEST_CHANGES')).toBe('Request Changes');
      expect(prReviewEventLabel('COMMENT')).toBe('Comment');

      expect(filterLabel('open')).toBe('Offen');
      expect(filterLabel('closed')).toBe('Geschlossen');
      expect(filterLabel('all')).toBe('Alle');

      expect(authSourceLabel('pat')).toBe('Personal Access Token');
      expect(authSourceLabel('gh-cli')).toBe('gh CLI');
      expect(authSourceLabel('env')).toBe('Umgebungsvariable');
      expect(authSourceLabel('anonymous')).toBe('Anonym');
      expect(authSourceLabel('other')).toBe('other');
    });

    it('parses comma-separated labels cleanly', () => {
      expect(parseLabelsCsv('bug, frontend , , enhancement,')).toEqual([
        'bug',
        'frontend',
        'enhancement',
      ]);
      expect(parseLabelsCsv('   ,  ')).toEqual([]);
      expect(parseLabelsCsv('')).toEqual([]);
    });
  });

  describe('Release Studio helpers', () => {
    it('builds deduplicated bump buttons ignoring empty entries', () => {
      expect(buildBumpButtons(null)).toEqual([]);
      expect(buildBumpButtons(undefined)).toEqual([]);

      const opts: VersionBumpOptions = {
        latestTag: 'v1.0.0',
        recommended: 'v1.1.0',
        patch: 'v1.0.1',
        minor: 'v1.1.0',
        major: 'v2.0.0',
        prerelease: '   ',
        reason: 'feat commits',
      };
      expect(buildBumpButtons(opts)).toEqual([
        { key: 'recommended', label: 'Empfohlen', version: 'v1.1.0', bumpParam: '' },
        { key: 'patch', label: 'Patch', version: 'v1.0.1', bumpParam: 'patch' },
        { key: 'major', label: 'Major', version: 'v2.0.0', bumpParam: 'major' },
      ]);
    });

    it('counts enabled release pipeline steps including commitChangelog dependency', () => {
      expect(
        countEnabledPipelineSteps({
          writeChangelogFile: true,
          commitChangelog: true,
          pushBranch: true,
          createTag: true,
          pushTag: true,
          publishForgeRelease: true,
        }),
      ).toBe(6);

      expect(
        countEnabledPipelineSteps({
          writeChangelogFile: false,
          commitChangelog: true,
          pushBranch: true,
          createTag: false,
          pushTag: false,
          publishForgeRelease: true,
        }),
      ).toBe(2);

      expect(
        countEnabledPipelineSteps({
          writeChangelogFile: false,
          commitChangelog: false,
          pushBranch: false,
          createTag: false,
          pushTag: false,
          publishForgeRelease: false,
        }),
      ).toBe(0);
    });

    it('maps bump types, preflight checks, and verdicts to badge statuses', () => {
      expect(bumpTypeBadgeStatus('major')).toBe('danger');
      expect(bumpTypeBadgeStatus('MINOR')).toBe('info');
      expect(bumpTypeBadgeStatus('patch')).toBe('success');
      expect(bumpTypeBadgeStatus('prerelease')).toBe('neutral');
      expect(bumpTypeBadgeStatus('')).toBe('neutral');

      expect(preflightCheckStatus({ status: 'pass' })).toBe('success');
      expect(preflightCheckStatus({ status: 'OK' })).toBe('success');
      expect(preflightCheckStatus({ status: 'success' })).toBe('success');
      expect(preflightCheckStatus({ status: 'warn' })).toBe('warning');
      expect(preflightCheckStatus({ status: 'warning' })).toBe('warning');
      expect(preflightCheckStatus({ status: 'fail' })).toBe('danger');
      expect(preflightCheckStatus({ status: 'failed' })).toBe('danger');
      expect(preflightCheckStatus({ status: 'error' })).toBe('danger');
      expect(preflightCheckStatus({ status: 'skip' })).toBe('neutral');

      expect(preflightVerdictStatus('READY')).toBe('success');
      expect(preflightVerdictStatus('pass')).toBe('success');
      expect(preflightVerdictStatus('ok')).toBe('success');
      expect(preflightVerdictStatus('WARN')).toBe('warning');
      expect(preflightVerdictStatus('warning')).toBe('warning');
      expect(preflightVerdictStatus('BLOCKED')).toBe('danger');
      expect(preflightVerdictStatus('fail')).toBe('danger');
      expect(preflightVerdictStatus('failed')).toBe('danger');
      expect(preflightVerdictStatus('unknown')).toBe('neutral');
    });

    it('maps release step statuses and labels', () => {
      expect(stepBadgeStatus({ status: 'ok' })).toBe('success');
      expect(stepBadgeStatus({ status: 'failed' })).toBe('danger');
      expect(stepBadgeStatus({ status: 'skipped' })).toBe('neutral');

      expect(stepStatusLabel('ok')).toBe('Erfolgreich');
      expect(stepStatusLabel('skipped')).toBe('Übersprungen');
      expect(stepStatusLabel('failed')).toBe('Fehlgeschlagen');
      expect(stepStatusLabel('running')).toBe('running');
      expect(stepStatusLabel('')).toBe('Unbekannt');

      expect(stepLabel('changelog')).toBe('CHANGELOG.md aktualisieren');
      expect(stepLabel('commit')).toBe('CHANGELOG.md committen');
      expect(stepLabel('push_branch')).toBe('Branch zum Remote pushen');
      expect(stepLabel('create_tag')).toBe('Annotierten Git-Tag erstellen');
      expect(stepLabel('push_tag')).toBe('Git-Tag zum Remote pushen');
      expect(stepLabel('forge_release')).toBe('GitHub / GitLab Release');
      expect(stepLabel('custom_step')).toBe('custom_step');
    });

    it('builds release titles with repoName -> layerName -> workspaceName precedence', () => {
      expect(buildReleaseTitle('ws', 'repo', 'v1.2.3', 'layer')).toBe('repo v1.2.3');
      expect(buildReleaseTitle('ws', '   ', 'v1.2.3', 'layer')).toBe('layer v1.2.3');
      expect(buildReleaseTitle('ws', undefined, 'v1.2.3', undefined)).toBe('ws v1.2.3');
      expect(buildReleaseTitle(undefined, undefined, 'v1.2.3')).toBe('v1.2.3');
      expect(buildReleaseTitle('ws', '', '')).toBe('ws');
      expect(buildReleaseTitle('', '', '')).toBe('');
    });

    it('detects prerelease tags case-insensitively', () => {
      expect(looksLikePrerelease('v1.0.0-alpha.1')).toBe(true);
      expect(looksLikePrerelease('v1.0.0-BETA')).toBe(true);
      expect(looksLikePrerelease('v2.0.0-rc1')).toBe(true);
      expect(looksLikePrerelease('v2.0.0-pre')).toBe(true);
      expect(looksLikePrerelease('v2.0.0-next.2')).toBe(true);
      expect(looksLikePrerelease('v2.0.0-dev')).toBe(true);
      expect(looksLikePrerelease('v2.0.0')).toBe(false);
    });
  });

  describe('Sync helpers', () => {
    it('merges and sorts local and remote branches', () => {
      const resp: ForgeBranchesResponse = {
        currentBranch: 'feature/ui',
        localBranches: ['zeta', 'main', 'feature/ui', ''],
        remoteBranches: [
          { name: 'main', protected: true, default: true, commitSha: '1111111aaaa' },
          { name: 'release/v1', protected: true, default: false, commitSha: '2222222bbbb' },
          { name: '', protected: false },
          { name: 'alpha-remote', protected: false, commitSha: '3333333cccc' },
        ],
      };

      const rows = buildBranchRows(resp, null, 'feature/ui');
      expect(rows.map((r) => r.name)).toEqual([
        'feature/ui',
        'main',
        'zeta',
        'alpha-remote',
        'release/v1',
      ]);
      expect(rows[0]).toEqual({
        name: 'feature/ui',
        isCurrent: true,
        isLocal: true,
        isRemote: false,
        isDefault: false,
        protected: false,
      });
      expect(rows[1]).toEqual({
        name: 'main',
        isCurrent: false,
        isLocal: true,
        isRemote: true,
        isDefault: true,
        protected: true,
        commitSha: '1111111aaaa',
      });
      expect(rows[4]).toEqual({
        name: 'release/v1',
        isCurrent: false,
        isLocal: false,
        isRemote: true,
        isDefault: false,
        protected: true,
        commitSha: '2222222bbbb',
      });
    });

    it('falls back to syncStatus.localBranches when branchesResponse is missing', () => {
      const rows = buildBranchRows(null, { localBranches: ['develop', 'main'] }, 'main');
      expect(rows.map((r) => r.name)).toEqual(['main', 'develop']);
      expect(rows[0].isCurrent).toBe(true);
      expect(rows[0].isLocal).toBe(true);
      expect(rows[0].isRemote).toBe(false);
    });

    it('maps auth modes, auth used badges, operations, and branch origins', () => {
      expect(authModeLabel('pat-https')).toBe('PAT über HTTPS aktiv');
      expect(authModeLabel('pat-https-fallback')).toBe('PAT-HTTPS Fallback bereit');
      expect(authModeLabel('ssh')).toBe('SSH');
      expect(authModeLabel('anonymous')).toBe('Anonym');
      expect(authModeLabel(undefined)).toBe('Anonym');

      expect(authModeBadgeStatus('pat-https')).toBe('success');
      expect(authModeBadgeStatus('pat-https-fallback')).toBe('info');
      expect(authModeBadgeStatus('ssh')).toBe('neutral');
      expect(authModeBadgeStatus('anonymous')).toBe('warning');
      expect(authModeBadgeStatus(undefined)).toBe('warning');

      expect(authUsedBadgeStatus('pat-https')).toBe('success');
      expect(authUsedBadgeStatus('pat-https-override')).toBe('success');
      expect(authUsedBadgeStatus('ssh')).toBe('info');
      expect(authUsedBadgeStatus('anonymous')).toBe('warning');
      expect(authUsedBadgeStatus('other')).toBe('neutral');
      expect(authUsedBadgeStatus(undefined)).toBe('neutral');

      expect(operationLabel('fetch')).toBe('Fetch');
      expect(operationLabel('pull')).toBe('Pull');
      expect(operationLabel('push')).toBe('Push');
      expect(operationLabel('switch_branch')).toBe('Branch-Wechsel');
      expect(operationLabel('rebase')).toBe('rebase');
      expect(operationLabel('')).toBe('Git-Aktion');

      expect(branchOriginLabel({ isLocal: true, isRemote: true })).toBe('Lokal & Remote');
      expect(branchOriginLabel({ isLocal: true, isRemote: false })).toBe('Lokal');
      expect(branchOriginLabel({ isLocal: false, isRemote: true })).toBe('Remote');
    });
  });

  describe('CI helpers', () => {
    it('detects running and cancelable pipeline statuses', () => {
      expect(isRunningStatus('running')).toBe(true);
      expect(isRunningStatus('IN_PROGRESS')).toBe(true);
      expect(isRunningStatus('active')).toBe(true);
      expect(isRunningStatus('pending')).toBe(false);
      expect(isRunningStatus('success')).toBe(false);

      for (const s of [
        'running',
        'in_progress',
        'active',
        'pending',
        'queued',
        'waiting',
        'created',
        'preparing',
      ]) {
        expect(isCancelableStatus(s)).toBe(true);
      }
      expect(isCancelableStatus('completed')).toBe(false);
      expect(isCancelableStatus('success')).toBe(false);
      expect(isCancelableStatus('failed')).toBe(false);
    });

    it('maps pipeline status and conclusion to badge statuses', () => {
      expect(pipelineBadgeStatus('running')).toBe('info');
      expect(pipelineBadgeStatus('in_progress', '')).toBe('info');
      expect(pipelineBadgeStatus('success')).toBe('success');
      expect(pipelineBadgeStatus('passed')).toBe('success');
      expect(pipelineBadgeStatus('completed', 'success')).toBe('success');

      expect(pipelineBadgeStatus('failed')).toBe('danger');
      expect(pipelineBadgeStatus('failure')).toBe('danger');
      expect(pipelineBadgeStatus('error')).toBe('danger');
      expect(pipelineBadgeStatus('completed', 'failure')).toBe('danger');
      expect(pipelineBadgeStatus('completed', 'timed_out')).toBe('danger');
      expect(pipelineBadgeStatus('completed', 'failed')).toBe('danger');

      expect(pipelineBadgeStatus('pending')).toBe('warning');
      expect(pipelineBadgeStatus('queued')).toBe('warning');
      expect(pipelineBadgeStatus('waiting')).toBe('warning');
      expect(pipelineBadgeStatus('manual')).toBe('warning');
      expect(pipelineBadgeStatus('canceled')).toBe('warning');
      expect(pipelineBadgeStatus('cancelled')).toBe('warning');
      expect(pipelineBadgeStatus('completed', 'cancelled')).toBe('warning');
      expect(pipelineBadgeStatus('completed', 'canceled')).toBe('warning');
      expect(pipelineBadgeStatus('completed', 'action_required')).toBe('warning');

      expect(pipelineBadgeStatus('skipped')).toBe('neutral');
      expect(pipelineBadgeStatus('completed', 'skipped')).toBe('neutral');
    });

    it('formats pipeline status with optional distinct conclusion', () => {
      expect(formatPipelineStatus('')).toBe('unbekannt');
      expect(formatPipelineStatus('   ', 'success')).toBe('unbekannt');
      expect(formatPipelineStatus('completed', 'success')).toBe('completed (success)');
      expect(formatPipelineStatus('success', 'SUCCESS')).toBe('success');
      expect(formatPipelineStatus('running', '')).toBe('running');
      expect(formatPipelineStatus('  queued  ')).toBe('queued');
    });
  });
});
