/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { SystemConfig } from '@/stores/system-config-store'

export function applyFaviconToDom(url: string) {
  if (typeof document === 'undefined' || !url) return
  try {
    const next = new URL(url, window.location.href).href
    const existing =
      document.querySelectorAll<HTMLLinkElement>('link[rel~="icon"]')
    if (existing.length === 1 && existing[0].href === next) return
    const link = document.createElement('link')
    link.rel = 'icon'
    link.href = url
    existing.forEach((l) => l.remove())
    document.head.appendChild(link)
  } catch {
    // Ignore malformed URLs
  }
}

function upsertMetaTag(name: string, content: string) {
  let meta = document.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)
  if (!content) {
    meta?.remove()
    return
  }
  if (!meta) {
    meta = document.createElement('meta')
    meta.name = name
    document.head.appendChild(meta)
  }
  meta.content = content
}

const AGENT_STYLE_ELEMENT_ID = 'newapi-agent-whitelabel-style'

export function applyAgentWhiteLabelToDom(config: Partial<SystemConfig>) {
  if (typeof document === 'undefined') return

  const title = config.seoTitle?.trim() || (config.agentSite ? config.systemName?.trim() : '')
  if (title) {
    document.title = title
  }
  if (config.agentSite || config.seoDescription) {
    upsertMetaTag('description', config.seoDescription?.trim() ?? '')
  }
  if (config.agentSite || config.seoKeywords) {
    upsertMetaTag('keywords', config.seoKeywords?.trim() ?? '')
  }

  const brandColor = config.brandColor?.trim() ?? ''
  const customCss = config.customCss?.trim() ?? ''
  const existingStyle = document.querySelector<HTMLStyleElement>(
    `#${AGENT_STYLE_ELEMENT_ID}`
  )

  if (!brandColor && !customCss) {
    existingStyle?.remove()
    return
  }

  const rules: string[] = []
  if (/^#[0-9a-fA-F]{3,8}$/.test(brandColor)) {
    rules.push(`:root, .dark { --primary: ${brandColor}; --ring: ${brandColor}; }`)
  }
  if (customCss) {
    rules.push(customCss)
  }

  const styleEl = existingStyle ?? document.createElement('style')
  styleEl.id = AGENT_STYLE_ELEMENT_ID
  styleEl.textContent = rules.join('\n')
  if (!existingStyle) {
    document.head.appendChild(styleEl)
  }
}
