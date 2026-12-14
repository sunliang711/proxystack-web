import { h } from 'vue'
import { NIcon, NSpace, NTooltip } from 'naive-ui'
import { ChatbubbleEllipsesOutline, InformationCircleOutline } from '@vicons/ionicons5'

/** 表头文字加一个悬停说明图标，用于解释列含义。 */
export function tipTitle(label: string, tip: string) {
  return () =>
    h(NSpace, { size: 4, align: 'center', wrap: false }, () => [
      label,
      h(NTooltip, { style: 'max-width: min(420px, calc(100vw - 32px))' }, {
        trigger: () => h(NIcon, { size: 14, style: 'opacity: 0.5; cursor: help', 'aria-label': `${label}说明` }, () => h(InformationCircleOutline)),
        default: () => tip,
      }),
    ])
}

/** 列表行内注释提示图标：仅在有注释时渲染，悬停以 Tooltip 查看完整注释。 */
export function rowNoteTip(note?: string) {
  const text = note?.trim()
  if (!text) return null
  return h(NTooltip, { style: 'max-width: min(420px, calc(100vw - 32px))' }, {
    trigger: () =>
      h(
        NIcon,
        {
          size: 15,
          style: 'opacity: 0.78; cursor: help; flex-shrink: 0; color: var(--ps-accent)',
          'aria-label': '查看注释',
        },
        () => h(ChatbubbleEllipsesOutline),
      ),
    default: () => h('div', { style: 'white-space: pre-wrap; overflow-wrap: anywhere' }, text),
  })
}
