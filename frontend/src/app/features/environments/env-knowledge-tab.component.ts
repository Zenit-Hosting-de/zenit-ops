import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZSelect,
  ZToast,
} from 'zenit-ui';
import { EnvironmentsApiService } from '../../core/environments-api.service';
import {
  EnvKnowledgeCategory,
  EnvKnowledgeEntry,
  Environment,
} from '../../core/environments.models';
import { extractError } from '../../core/utils/error.util';
import {
  KNOWLEDGE_CATEGORIES,
  knowledgeCategoryLabel,
  parseKnowledgeTags,
  sourceBadgeStatus,
} from './environments-ui.util';

@Component({
  selector: 'app-env-knowledge-tab',
  standalone: true,
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './env-knowledge-tab.component.html',
  styleUrl: './env-knowledge-tab.component.css',
})
export class EnvKnowledgeTabComponent {
  private readonly api = inject(EnvironmentsApiService);
  private readonly toast = inject(ZToast);

  readonly workspaceId = input.required<string>();
  readonly selectedEnv = input<Environment | null>(null);
  readonly isCreatingNew = input.required<boolean>();

  readonly environmentReplaced = output<Environment>();
  readonly knowledgeEntryAdded = output<{ envId: string; entry: EnvKnowledgeEntry }>();
  readonly knowledgeEntryDeleted = output<{ envId: string; entryId: string }>();
  readonly errorChange = output<string | null>();

  readonly knowledgeCategories = KNOWLEDGE_CATEGORIES;
  readonly knowledgeCategoryLabel = knowledgeCategoryLabel;
  readonly sourceBadgeStatus = sourceBadgeStatus;

  readonly kbTitle = signal<string>('');
  readonly kbCategory = signal<EnvKnowledgeCategory>('general');
  readonly kbContent = signal<string>('');
  readonly kbTags = signal<string>('');
  readonly savingKb = signal<boolean>(false);
  readonly kbFilterCategory = signal<string>('all');

  readonly knowledgeEntries = computed<EnvKnowledgeEntry[]>(
    () => this.selectedEnv()?.knowledge ?? [],
  );

  readonly filteredKnowledge = computed<EnvKnowledgeEntry[]>(() => {
    const cat = this.kbFilterCategory();
    const list = this.knowledgeEntries();
    if (cat === 'all') return list;
    return list.filter((e) => e.category === cat);
  });

  async addKnowledgeEntry(): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    const title = this.kbTitle().trim();
    const content = this.kbContent().trim();
    if (!wsId || !env || !title || !content) return;

    const tags = parseKnowledgeTags(this.kbTags());

    this.savingKb.set(true);
    this.errorChange.emit(null);
    try {
      const res = await this.api.addKnowledge(wsId, env.id, {
        category: this.kbCategory(),
        title,
        content,
        tags,
      });
      if (res.environment) {
        this.environmentReplaced.emit(res.environment);
      } else if (res.entry) {
        this.knowledgeEntryAdded.emit({ envId: env.id, entry: res.entry });
      }
      this.kbTitle.set('');
      this.kbContent.set('');
      this.kbTags.set('');
      this.toast.success('Wissenseintrag gespeichert.');
    } catch (err: unknown) {
      this.errorChange.emit(extractError(err));
    } finally {
      this.savingKb.set(false);
    }
  }

  async deleteKnowledgeEntry(entryId: string): Promise<void> {
    const wsId = this.workspaceId();
    const env = this.selectedEnv();
    if (!wsId || !env) return;

    try {
      await this.api.deleteKnowledge(wsId, env.id, entryId);
      this.knowledgeEntryDeleted.emit({ envId: env.id, entryId });
      this.toast.success('Wissenseintrag gelöscht.');
    } catch (err: unknown) {
      this.errorChange.emit(extractError(err));
    }
  }
}
