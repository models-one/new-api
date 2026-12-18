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
export interface CustomGroupRatioRow {
  id: string
  group: string
  rate: string
}

let rowSeq = 0
export function nextCustomRatioRowId(): string {
  rowSeq += 1
  return `ugr-${rowSeq}`
}

export function parseCustomGroupRatiosToRows(
  raw?: string
): CustomGroupRatioRow[] {
  if (!raw || !raw.trim()) return []
  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return []
    }
    return Object.entries(parsed)
      .filter(([, val]) => Number(val) > 0)
      .map(([group, val]) => ({
        id: nextCustomRatioRowId(),
        group,
        rate: String(val),
      }))
  } catch {
    return []
  }
}

export function serializeCustomGroupRatios(rows: CustomGroupRatioRow[]): {
  json: string
  error?: string
} {
  const result: Record<string, number> = {}
  for (const row of rows) {
    const group = row.group.trim()
    const rateStr = row.rate.trim()
    if (!group && !rateStr) continue
    if (!group) {
      return { json: '', error: 'Group is required for each override row' }
    }
    const num = Number(rateStr)
    if (!num || Number.isNaN(num) || num <= 0) {
      return { json: '', error: `Invalid ratio for group ${group}` }
    }
    result[group] = num
  }
  if (Object.keys(result).length === 0) {
    return { json: '' }
  }
  return { json: JSON.stringify(result) }
}

export function formatCustomRatioSummary(
  customRatio?: number,
  customGroupRatios?: string
): string {
  const parts: string[] = []
  if (customRatio && customRatio > 0) {
    parts.push(`${Number(customRatio.toFixed(4))}x`)
  }
  const groupCount = parseCustomGroupRatiosToRows(customGroupRatios).length
  if (groupCount > 0) {
    parts.push(`+${groupCount}`)
  }
  return parts.join(' ')
}
