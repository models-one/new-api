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
import { api } from '@/lib/api'

import type {
  AgentChild,
  AgentChildPricingRow,
  AgentDnsServerInfo,
  AgentDomain,
  AgentDomainBrandingPayload,
  AgentLedgerRow,
  AgentPricingRow,
  AgentSelf,
  AgentType,
  AgentWithdrawRow,
  MerchantSubUserListResult,
} from './types'

interface Envelope<T> {
  success: boolean
  message: string
  data: T
}

export async function getSelfAgent(): Promise<{
  is_agent: boolean
  agent?: AgentSelf
}> {
  const res =
    await api.get<Envelope<{ is_agent: boolean; agent?: AgentSelf }>>(
      '/api/agent/self'
    )
  return res.data.data
}

export async function getMerchantSubUsers(params: {
  page: number
  page_size: number
  keyword?: string
}): Promise<MerchantSubUserListResult> {
  const res = await api.get<Envelope<MerchantSubUserListResult>>(
    '/api/agent/sub-users',
    { params }
  )
  return res.data.data ?? { items: [], total: 0 }
}

export async function transferMerchantSubUserQuota(
  subUserId: number,
  payload: {
    amount: number
    direction: 'credit' | 'debit'
    note?: string
  }
) {
  const res = await api.post<
    Envelope<{ owner_quota: number; sub_user_quota: number }>
  >(`/api/agent/sub-users/${subUserId}/transfer`, payload)
  return res.data
}

export async function updateMerchantSubUserRatio(
  subUserId: number,
  payload: {
    custom_ratio: number
    custom_group_ratios: string
  }
) {
  const res = await api.put<Envelope<null>>(
    `/api/agent/sub-users/${subUserId}/ratio`,
    payload
  )
  return res.data
}

export async function getChildAgents(): Promise<AgentChild[]> {
  const res = await api.get<Envelope<AgentChild[]>>('/api/agent/children')
  return res.data.data ?? []
}

export async function createSubAgent(payload: {
  user_id: number
  type: AgentType
  name: string
}) {
  const res = await api.post<Envelope<AgentSelf>>(
    '/api/agent/children',
    payload
  )
  return res.data
}

export async function setChildRebateRate(childId: number, ratePercent: number) {
  const res = await api.put<Envelope<null>>(
    `/api/agent/children/${childId}/rebate`,
    { rate_percent: ratePercent }
  )
  return res.data
}

export async function getSelfPricing(): Promise<AgentPricingRow[]> {
  const res = await api.get<Envelope<AgentPricingRow[]>>('/api/agent/pricing')
  return res.data.data ?? []
}

export async function setSellRate(group: string, rate: number) {
  const res = await api.put<Envelope<null>>('/api/agent/pricing/sell', {
    group,
    rate,
  })
  return res.data
}

export async function getChildPricing(
  childId: number
): Promise<AgentChildPricingRow[]> {
  const res = await api.get<Envelope<AgentChildPricingRow[]>>(
    `/api/agent/children/${childId}/pricing`
  )
  return res.data.data ?? []
}

export async function setChildCostRate(
  childId: number,
  group: string,
  rate: number
) {
  const res = await api.put<Envelope<null>>(
    `/api/agent/children/${childId}/pricing/cost`,
    { group, rate }
  )
  return res.data
}

export async function getAgentDomains(): Promise<AgentDomain[]> {
  const res = await api.get<Envelope<AgentDomain[]>>('/api/agent/domains')
  return res.data.data ?? []
}

export async function getAgentDnsServerInfo(): Promise<AgentDnsServerInfo> {
  const res = await api.get<Envelope<AgentDnsServerInfo>>(
    '/api/agent/domains/server-info'
  )
  return (
    res.data.data ?? {
      server_target: 'models.one',
      recommended_record: 'CNAME',
      verify_subdomain: '_domain-verify',
      verify_token_prefix: 'newapi-agent-verify=',
    }
  )
}

export async function bindAgentDomain(domain: string) {
  const res = await api.post<Envelope<AgentDomain>>('/api/agent/domains', {
    domain,
  })
  return res.data
}

export async function verifyAgentDomain(id: number) {
  const res = await api.post<Envelope<null>>(`/api/agent/domains/${id}/verify`)
  return res.data
}

export async function updateAgentDomainBranding(
  id: number,
  patch: AgentDomainBrandingPayload
) {
  const res = await api.put<Envelope<null>>(
    `/api/agent/domains/${id}/branding`,
    patch
  )
  return res.data
}

export async function unbindAgentDomain(id: number) {
  const res = await api.delete<Envelope<null>>(`/api/agent/domains/${id}`)
  return res.data
}

export async function uploadAgentLogo(file: File) {
  const formData = new FormData()
  formData.append('file', file)
  const res = await api.post<Envelope<{ url: string }>>(
    '/api/agent/upload/logo',
    formData,
    {
      headers: {
        'Content-Type': 'multipart/form-data',
      },
    }
  )
  return res.data
}

export async function getAgentLedger(page = 1): Promise<AgentLedgerRow[]> {
  const res = await api.get<Envelope<AgentLedgerRow[]>>(
    `/api/agent/ledger?page=${page}`
  )
  return res.data.data ?? []
}

export async function getAgentWithdraws(page = 1): Promise<AgentWithdrawRow[]> {
  const res = await api.get<Envelope<AgentWithdrawRow[]>>(
    `/api/agent/withdraw?page=${page}`
  )
  return res.data.data ?? []
}

export async function createAgentWithdraw(quota: number, payeeInfo: string) {
  const res = await api.post<Envelope<AgentWithdrawRow>>(
    '/api/agent/withdraw',
    { quota, payee_info: payeeInfo }
  )
  return res.data
}

export async function transferAgentEarningToQuota(amount: number) {
  const res = await api.post<
    Envelope<{ earning_quota: number; user_quota: number }>
  >('/api/agent/wallet/transfer-to-quota', { amount })
  return res.data
}
