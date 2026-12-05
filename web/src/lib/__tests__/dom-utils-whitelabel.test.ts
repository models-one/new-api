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
import { beforeEach, describe, expect, it } from 'vitest'

import { applyAgentWhiteLabelToDom } from '@/lib/dom-utils'
import { mapStatusDataToConfig } from '@/lib/status-query'

describe('merchant white-label DOM & status mapping', () => {
  beforeEach(() => {
    document.title = 'New API'
    document.head.innerHTML = ''
  })

  it('maps white-label merchant status fields including purchaseUrl and branding', () => {
    const mapped = mapStatusDataToConfig({
      agent_site: true,
      system_name: 'Merchant AI',
      logo: '/agent-assets/12/logo.png',
      brand_color: '#2563eb',
      custom_css: '.hero { opacity: 0.95; }',
      seo_title: 'Merchant AI Gateway',
      seo_description: 'Enterprise AI API',
      seo_keywords: 'llm,api',
      purchase_url: 'https://pay.merchant.example',
    })

    expect(mapped.agentSite).toBe(true)
    expect(mapped.systemName).toBe('Merchant AI')
    expect(mapped.logo).toBe('/agent-assets/12/logo.png')
    expect(mapped.brandColor).toBe('#2563eb')
    expect(mapped.customCss).toBe('.hero { opacity: 0.95; }')
    expect(mapped.seoTitle).toBe('Merchant AI Gateway')
    expect(mapped.purchaseUrl).toBe('https://pay.merchant.example')
  })

  it('injects SEO meta tags, brand primary color, and custom CSS, and cleans up when cleared', () => {
    applyAgentWhiteLabelToDom({
      agentSite: true,
      systemName: 'Merchant AI',
      brandColor: '#10b981',
      customCss: '.custom-banner { display: block; }',
      seoTitle: 'Merchant AI Portal',
      seoDescription: 'White-label merchant portal',
      seoKeywords: 'merchant,ai',
    })

    expect(document.title).toBe('Merchant AI Portal')
    expect(
      document
        .querySelector('meta[name="description"]')
        ?.getAttribute('content')
    ).toBe('White-label merchant portal')
    expect(
      document.querySelector('meta[name="keywords"]')?.getAttribute('content')
    ).toBe('merchant,ai')

    const styleEl = document.querySelector('#newapi-agent-whitelabel-style')
    expect(styleEl).not.toBeNull()
    expect(styleEl?.textContent).toContain('--primary: #10b981')
    expect(styleEl?.textContent).toContain('.custom-banner { display: block; }')

    applyAgentWhiteLabelToDom({
      agentSite: false,
      brandColor: '',
      customCss: '',
    })
    expect(document.querySelector('#newapi-agent-whitelabel-style')).toBeNull()
  })
})
