/**
 * Copyright (c) 2025 Nekorg All rights reserved.
 * Use of this source code is governed by a BSD-style
 * license that can be found in the LICENSE file.
 *
 * SPDX-License-Identifier: bsd
 */

import { inBrowser, onContentUpdated, type Theme } from 'vitepress'
import PawbarTheme from 'vitepress-theme-pawbar'

const key = 'pawbar-docs-tab'

const labelOf = (input: Element) => input.nextElementSibling?.textContent?.trim()

// shows this tab in every group that has it, without moving `fixed` on screen
function showTab(name: string, fixed?: Element | null, except?: Element | null) {
  const root = document.documentElement
  const top = fixed?.getBoundingClientRect().top ?? 0
  root.style.overflowAnchor = 'none'

  for (const group of document.querySelectorAll('.vp-code-group')) {
    if (group === except) continue
    const inputs = [...group.querySelectorAll<HTMLInputElement>('.tabs input')]
    const blocks = [...(group.querySelector('.blocks')?.children ?? [])]
    const i = inputs.findIndex((input) => labelOf(input) === name)
    if (i < 0 || !blocks[i]) continue
    inputs[i].checked = true
    blocks.forEach((block, n) => block.classList.toggle('active', n === i))
  }

  if (fixed) window.scrollBy({ top: fixed.getBoundingClientRect().top - top, behavior: 'instant' })
  requestAnimationFrame(() => (root.style.overflowAnchor = ''))
}

export default {
  extends: PawbarTheme,
  setup() {
    if (!inBrowser) return

    // vitepress scrolls to the tabs it switches, so it only gets the clicked one
    window.addEventListener('click', (e) => {
      const input = e.target as Element
      if (!input.matches?.('.vp-code-group .tabs input')) return
      const name = labelOf(input)
      if (!name) return
      localStorage.setItem(key, name)
      const group = input.closest('.vp-code-group')
      showTab(name, group, group)
    }, { capture: true })

    onContentUpdated(() => {
      const name = localStorage.getItem(key)
      const target = document.getElementById(decodeURIComponent(location.hash.slice(1)))
      if (name) showTab(name, target)
    })
  },
} satisfies Theme
