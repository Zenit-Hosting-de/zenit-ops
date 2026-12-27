import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  ZAlert,
  ZBadge,
  ZButton,
  ZCheckbox,
  ZField,
  ZIcon,
  ZInput,
  ZPanel,
  ZPanelActions,
  ZSegment,
  ZSegmentOption,
  ZSelect,
} from 'zenit-ui';
import { APIEnvironment } from '../../core/devops-deep-api.service';
import {
  ASSERTION_TYPES,
  AUTH_TYPE_OPTIONS,
  AUTH_VAR_HINT,
  ActiveRouteSource,
  ApiStudioAuthFieldChange,
  ApiStudioAuthState,
  AssertionPreset,
  AssertionRow,
  AssertionRowUpdate,
  BEARER_TOKEN_TEMPLATE,
  HTTP_METHODS,
  HeaderPreset,
  HeaderRow,
  HeaderRowUpdate,
  HttpMethod,
  RequestConfigTab,
  formatVarPlaceholder,
  getAssertionMeta,
  isTemplateRef,
} from './api-studio-ui.util';

@Component({
  selector: 'app-api-studio-request-builder',
  imports: [
    FormsModule,
    ZAlert,
    ZBadge,
    ZButton,
    ZCheckbox,
    ZField,
    ZIcon,
    ZInput,
    ZPanel,
    ZPanelActions,
    ZSegment,
    ZSelect,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './api-studio-request-builder.component.html',
  styleUrl: './api-studio-request-builder.component.css',
})
export class ApiStudioRequestBuilderComponent {
  readonly activeSavedId = input.required<string>();
  readonly activeRouteSource = input<ActiveRouteSource | null>(null);
  readonly method = input.required<HttpMethod>();
  readonly requestUrl = input.required<string>();
  readonly requestName = input.required<string>();
  readonly requestGroup = input.required<string>();
  readonly timeoutMs = input.required<number>();
  readonly auth = input.required<ApiStudioAuthState>();
  readonly followRedirects = input.required<boolean>();
  readonly activeEnvironment = input<APIEnvironment | null>(null);
  readonly requestTab = input.required<RequestConfigTab>();
  readonly requestTabOptions = input.required<readonly ZSegmentOption[]>();
  readonly headerRows = input.required<HeaderRow[]>();
  readonly requestBody = input.required<string>();
  readonly assertionRows = input.required<AssertionRow[]>();
  readonly methodSupportsBody = input.required<boolean>();
  readonly canSendRequest = input.required<boolean>();
  readonly sending = input.required<boolean>();
  readonly savingRequest = input.required<boolean>();
  readonly exportingCurl = input.required<boolean>();

  readonly copyCurl = output<void>();
  readonly resetBuilder = output<void>();
  readonly dismissRouteSource = output<void>();
  readonly methodChange = output<string>();
  readonly requestUrlChange = output<string>();
  readonly sendRequest = output<void>();
  readonly saveRequest = output<void>();
  readonly requestNameChange = output<string>();
  readonly requestGroupChange = output<string>();
  readonly timeoutChange = output<unknown>();
  readonly authTypeChange = output<string>();
  readonly authFieldChange = output<ApiStudioAuthFieldChange>();
  readonly followRedirectsChange = output<boolean>();
  readonly requestTabChange = output<string>();
  readonly headerPresetApply = output<HeaderPreset>();
  readonly addHeaderRow = output<void>();
  readonly updateHeaderRow = output<HeaderRowUpdate>();
  readonly removeHeaderRow = output<number>();
  readonly formatJsonBody = output<void>();
  readonly minifyJsonBody = output<void>();
  readonly requestBodyChange = output<string>();
  readonly assertionPresetAdd = output<AssertionPreset>();
  readonly addAssertionRow = output<void>();
  readonly updateAssertionRow = output<AssertionRowUpdate>();
  readonly removeAssertionRow = output<number>();

  readonly httpMethods = HTTP_METHODS;
  readonly authTypeOptions = AUTH_TYPE_OPTIONS;
  readonly assertionTypes = ASSERTION_TYPES;
  readonly authVarHint = AUTH_VAR_HINT;
  readonly bearerTokenTemplate = BEARER_TOKEN_TEMPLATE;

  readonly formatVarPlaceholder = formatVarPlaceholder;
  readonly isTemplateRef = isTemplateRef;
  readonly getAssertionMeta = getAssertionMeta;
}
