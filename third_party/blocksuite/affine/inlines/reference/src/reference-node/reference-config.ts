import { type BlockStdScope, ConfigExtensionFactory } from '@blocksuite/std';
import type { TemplateResult } from 'lit';

import type { AffineReference } from './reference-node';

/** 墨匣显式双链：节点的展示状态（服务端解析结果）。 */
export interface ReferenceDisplayLabel {
  text: string;
  deleted?: boolean;
  anchorMissing?: boolean;
}

export interface ReferenceNodeConfig {
  customContent?: (reference: AffineReference) => TemplateResult;
  interactable?: boolean;
  hidePopup?: boolean;
  /** 墨匣扩展：按解析结果返回展示文案；返回 null 走上游默认渲染。 */
  resolveLabel?: (reference: any) => ReferenceDisplayLabel | null;
  /** 墨匣扩展：点击接管（返回 true 表示不再走上游默认打开逻辑）。 */
  onOpen?: (reference: any, event?: MouseEvent) => boolean;
  /** 墨匣扩展：解析结果更新通知，provider 收到后刷新已挂载的节点。 */
  subscribeRefresh?: (listener: () => void) => () => void;
}

export const ReferenceNodeConfigExtension =
  ConfigExtensionFactory<ReferenceNodeConfig>('AffineReferenceNodeConfig');

export class ReferenceNodeConfigProvider {
  private _customContent:
    | ((reference: AffineReference) => TemplateResult)
    | undefined = undefined;

  private _hidePopup = false;

  private _interactable = true;

  private _resolveLabel:
    | ((reference: any) => ReferenceDisplayLabel | null)
    | undefined = undefined;

  private _onOpen: ((reference: any, event?: MouseEvent) => boolean) | undefined =
    undefined;

  private readonly _nodes = new Set<AffineReference>();

  private _refreshUnsub: (() => void) | undefined = undefined;

  get customContent() {
    return this._customContent;
  }

  get doc() {
    return this.std.store;
  }

  get hidePopup() {
    return this._hidePopup;
  }

  get interactable() {
    return this._interactable;
  }

  get resolveLabel() {
    return this._resolveLabel;
  }

  get onOpen() {
    return this._onOpen;
  }

  constructor(readonly std: BlockStdScope) {}

  setCustomContent(content: ReferenceNodeConfigProvider['_customContent']) {
    this._customContent = content;
  }

  setHidePopup(hidePopup: boolean) {
    this._hidePopup = hidePopup;
  }

  setInteractable(interactable: boolean) {
    this._interactable = interactable;
  }

  setResolveLabel(resolveLabel: ReferenceNodeConfig['resolveLabel']) {
    this._resolveLabel = resolveLabel;
  }

  setOnOpen(onOpen: ReferenceNodeConfig['onOpen']) {
    this._onOpen = onOpen;
  }

  setSubscribeRefresh(subscribe?: ReferenceNodeConfig['subscribeRefresh']) {
    if (!subscribe) return;
    this._refreshUnsub?.();
    this._refreshUnsub = subscribe(() => {
      for (const node of this._nodes) {
        node.requestUpdate();
      }
    });
  }

  attach(node: AffineReference) {
    this._nodes.add(node);
  }

  detach(node: AffineReference) {
    this._nodes.delete(node);
  }
}
