import { createModal } from '@blocksuite/affine-components/context-menu';
import { CloseIcon } from '@blocksuite/icons/lit';
import { ShadowlessElement } from '@blocksuite/std';
import { css, html, type TemplateResult } from 'lit';
import { property } from 'lit/decorators.js';

export class CenterPeek extends ShadowlessElement {
  static override styles = css`
    center-peek {
      flex-direction: column;
      position: absolute;
      top: 5%;
      left: 5%;
      width: 90%;
      height: 90%;
      box-shadow: 0 0 10px rgba(0, 0, 0, 0.05);
      border-radius: 12px;
    }

    .side-modal-content {
      flex: 1;
      overflow-y: auto;
    }

    .close-modal:hover {
      background-color: var(--affine-hover-color);
    }
    .close-modal {
      position: absolute;
      right: -32px;
      top: 0;
      width: 24px;
      height: 24px;
      border-radius: 4px;
      display: flex;
      align-items: center;
      justify-content: center;
      cursor: pointer;
    }
  `;

  override render() {
    return html`
      <div @click="${this.close}" class="close-modal">${CloseIcon()}</div>
      ${this.content}
    `;
  }

  @property({ attribute: false })
  accessor close: (() => void) | undefined = undefined;

  @property({ attribute: false })
  accessor content: TemplateResult | undefined = undefined;
}

type ActiveSideDetail = {
  modal: HTMLElement;
  container: CenterPeek;
  resolvers: Array<() => void>;
};

// 同一时间只保留一个行详情抽屉：再次打开时切换内容，而不是叠一层新面板。
let activeSideDetail: ActiveSideDetail | null = null;

export const popSideDetail = (template: TemplateResult) => {
  return new Promise<void>(res => {
    const current = activeSideDetail;
    if (current && current.modal.isConnected) {
      current.resolvers.push(res);
      current.container.content = template;
      // 切换事项后把详情内容滚回顶部，避免沿用上一条的滚动位置。
      requestAnimationFrame(() => {
        if (!current.modal.isConnected) return;
        const scroller = current.container.querySelector(
          'affine-data-view-record-detail > div:nth-child(2)'
        );
        if (scroller) scroller.scrollTop = 0;
      });
      return;
    }

    const modal = createModal(document.body);
    const entry: ActiveSideDetail = {
      modal,
      container: null as unknown as CenterPeek,
      resolvers: [res],
    };
    const close = () => {
      if (activeSideDetail === entry) activeSideDetail = null;
      modal.remove();
      for (const resolve of entry.resolvers.splice(0)) resolve();
    };
    const sideContainer = new CenterPeek();
    entry.container = sideContainer;
    sideContainer.content = template;
    sideContainer.close = close;
    modal.onclick = e => e.target === modal && close();
    modal.append(sideContainer);
    activeSideDetail = entry;
  });
};
