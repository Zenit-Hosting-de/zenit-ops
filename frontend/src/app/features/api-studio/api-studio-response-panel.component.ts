import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZDisclosure,
  ZEmptyState,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
} from 'zenit-ui';
import { APIExecuteResponse } from '../../core/models';
import {
  HttpMethod,
  KeyValuePair,
  formatApiStudioNum,
  formatApiStudioTime,
  formatAssertionSpecLabel,
  formatBytes,
  httpStatusBadge,
  responseStatusLabel,
} from './api-studio-ui.util';

@Component({
  selector: 'app-api-studio-response-panel',
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZDisclosure,
    ZEmptyState,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './api-studio-response-panel.component.html',
  styleUrl: './api-studio-response-panel.component.css',
})
export class ApiStudioResponsePanelComponent {
  readonly sending = input.required<boolean>();
  readonly method = input.required<HttpMethod>();
  readonly requestUrl = input.required<string>();
  readonly lastResponse = input<APIExecuteResponse | null>(null);
  readonly prettyPrintResponse = input.required<boolean>();
  readonly canPrettyPrintResponse = input.required<boolean>();
  readonly formattedResponseBody = input.required<string>();
  readonly responseHeadersList = input.required<KeyValuePair[]>();
  readonly passedAssertionsCount = input.required<number>();
  readonly shouldHighlightDebugCta = input.required<boolean>();
  readonly aiDebugFocus = input.required<string>();
  readonly aiDebugContextHint = input.required<string>();
  readonly debuggingWithAI = input.required<boolean>();

  readonly copyBody = output<void>();
  readonly togglePrettyPrint = output<void>();
  readonly aiDebugFocusChange = output<string>();
  readonly debugWithAI = output<void>();

  readonly httpStatusBadge = httpStatusBadge;
  readonly responseStatusLabel = responseStatusLabel;
  readonly formatAssertionSpecLabel = formatAssertionSpecLabel;
  readonly formatNum = formatApiStudioNum;
  readonly formatBytes = formatBytes;
  readonly formatTime = formatApiStudioTime;
}
