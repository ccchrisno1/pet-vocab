const codeKeys = (() => {
  const keys = {}
  for (let c = 65; c <= 90; c++) {
    const letter = String.fromCharCode(c)
    keys['Key' + letter] = letter
  }
  for (let d = 0; d <= 9; d++) keys['Digit' + d] = String(d)
  for (let i = 1; i <= 12; i++) keys['F' + i] = 'F' + i
  Object.assign(keys, {
    Comma: ',', Period: '.', Slash: '/', Semicolon: ';', Quote: "'",
    BracketLeft: '[', BracketRight: ']', Backslash: '\\', Minus: '-',
    Equal: '=', Backquote: '`', Space: 'Space', Enter: 'Enter', Tab: 'Tab',
    Backspace: 'Backspace', Delete: 'Delete', Insert: 'Insert', Home: 'Home',
    End: 'End', PageUp: 'PageUp', PageDown: 'PageDown', ArrowUp: 'Up',
    ArrowDown: 'Down', ArrowLeft: 'Left', ArrowRight: 'Right',
  })
  return keys
})()

// hotkeyStatus 返回快捷键状态文本和样式类；item 为后端配置项。
export function hotkeyStatus(item) {
  if (!item || !item.accelerator) return { text: '未设置，不会触发', kind: 'is-empty' }
  if (item.error) return { text: `未生效：${item.error}`, kind: 'is-error' }
  if (item.registered) return { text: '已生效', kind: 'is-ok' }
  return { text: '等待桌宠生效…', kind: 'is-pending' }
}

// keyToAccelerator 将 KeyboardEvent 转为 Ctrl+Shift+W 形式；缺少修饰键或不支持按键时返回空字符串。
export function keyToAccelerator(event) {
  const key = codeKeys[event.code]
  if (!key) return ''
  const modifiers = []
  if (event.ctrlKey) modifiers.push('Ctrl')
  if (event.altKey) modifiers.push('Alt')
  if (event.shiftKey) modifiers.push('Shift')
  if (event.metaKey) modifiers.push('Win')
  if (!modifiers.length) return ''
  return `${modifiers.join('+')}+${key}`
}
