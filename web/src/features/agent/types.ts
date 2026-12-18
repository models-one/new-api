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
export type AgentType = 'reseller' | 'affiliate'

export const AGENT_STATUS = {
  ACTIVE: 1,
  FROZEN: 2,
  SUSPENDED: 3,
} as const

export interface AgentSelf {
  id: number
  parent_agent_id: number
  level: number
  type: AgentType
  name: string
  status: number
  user_quota: number
  earning_quota: number
  history_earning_quota: number
  withdrawn_quota: number
  rebate_rate_percent: number
  aff_code?: string
  created_at: number
}

export interface AgentChild {
  id: number
  owner_user_id: number
  owner_username: string
  name: string
  type: AgentType
  level: number
  status: number
  rebate_rate_percent: number
  created_at: number
}

export interface MerchantSubUserRow {
  id: number
  username: string
  display_name: string
  email: string
  group: string
  status: number
  quota: number
  used_quota: number
  request_count: number
  custom_ratio?: number
  custom_group_ratios?: string
  is_sub_agent: boolean
  sub_agent_id?: number
  sub_agent_type?: AgentType
  sub_agent_name?: string
  created_at: number
}

export interface MerchantSubUserListResult {
  items: MerchantSubUserRow[]
  total: number
}

export interface AgentPricingRow {
  group: string
  platform_group_ratio?: number
  cost_rate: number
  sell_rate: number
  pending_cost_rate: number
  pending_effective_at: number
}

export interface AgentChildPricingRow {
  group: string
  platform_group_ratio?: number
  cost_rate: number
  pending_cost_rate: number
  pending_effective_at: number
}

export interface AgentAnnouncementItem {
  title: string
  content: string
  publishDate?: string
  type?: 'default' | 'ongoing' | 'warning' | 'important'
}

export interface AgentDnsServerInfo {
  server_target: string
  recommended_record?: 'CNAME' | 'A'
  verify_subdomain: string
  verify_token_prefix: string
}

export interface AgentDomain {
  id: number
  agent_id: number
  domain: string
  site_name: string
  site_logo: string
  brand_color: string
  custom_css: string
  home_content: string
  footer_html: string
  notice: string
  announcements: string
  docs_link: string
  purchase_url: string
  seo_title: string
  seo_description: string
  seo_keywords: string
  verify_token: string
  verified: boolean
  verified_at: number
}

export interface AgentDomainBrandingPayload {
  site_name: string
  site_logo: string
  brand_color: string
  custom_css: string
  home_content: string
  footer_html: string
  notice: string
  announcements: string
  docs_link: string
  purchase_url: string
  seo_title: string
  seo_description: string
  seo_keywords: string
}

export interface AgentLedgerRow {
  id: number
  direction: 'credit' | 'debit'
  amount: number
  balance_after: number
  source: string
  counterparty_user_id: number
  created_at: number
}

export interface AgentWithdrawRow {
  id: number
  quota: number
  status: number
  payee_info: string
  review_note: string
  created_at: number
}
