import { h } from 'vue'
import { NButton, NIcon, NSpace, NTooltip } from 'naive-ui'
import { ArrowDownOutline, ArrowUpOutline, ChatbubbleEllipsesOutline, InformationCircleOutline } from '@vicons/ionicons5'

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

function topBarArrowIcon() {
  return h(
    'svg',
    { viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' },
    [h('path', { d: 'M5 4h14' }), h('path', { d: 'M12 20V8' }), h('path', { d: 'M7 13l5-5 5 5' })],
  )
}

function bottomBarArrowIcon() {
  return h(
    'svg',
    { viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': 2, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' },
    [h('path', { d: 'M5 20h14' }), h('path', { d: 'M12 4v12' }), h('path', { d: 'M7 11l5 5 5-5' })],
  )
}

function sortIconButton(label: string, disabled: boolean, icon: () => ReturnType<typeof h>, onClick: () => void) {
  return h(NTooltip, null, {
    trigger: () =>
      h(
        NButton,
        {
          size: 'tiny',
          quaternary: true,
          disabled,
          'aria-label': label,
          style: 'padding: 0 4px',
          onClick,
        },
        { icon: () => h(NIcon, { size: 14 }, icon) },
      ),
    default: () => label,
  })
}

/** 排序操作图标组：置顶、上移、下移、置底。 */
export function sortActionButtons(index: number, total: number, onMoveTo: (targetIndex: number) => void) {
  const atTop = index <= 0
  const atBottom = index < 0 || index >= total - 1
  return [
    sortIconButton('置顶', atTop, topBarArrowIcon, () => onMoveTo(0)),
    sortIconButton('上移', atTop, () => h(ArrowUpOutline), () => onMoveTo(index - 1)),
    sortIconButton('下移', atBottom, () => h(ArrowDownOutline), () => onMoveTo(index + 1)),
    sortIconButton('置底', atBottom, bottomBarArrowIcon, () => onMoveTo(total - 1)),
  ]
}
