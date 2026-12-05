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
import { useEffect, useState } from 'react'

import { useAuthStore } from '@/stores/auth-store'

import { getSelfAgent } from './api'

let cachedUserId: number | null = null
let cachedValue: boolean | null = null
let inFlight: Promise<boolean> | null = null

function resolveIsAgent(userId: number): Promise<boolean> {
  if (cachedUserId === userId && cachedValue !== null) {
    return Promise.resolve(cachedValue)
  }
  if (!inFlight) {
    inFlight = getSelfAgent()
      .then((data) => {
        cachedUserId = userId
        cachedValue = Boolean(data.is_agent)
        return cachedValue
      })
      .catch(() => false)
      .finally(() => {
        inFlight = null
      })
  }
  return inFlight
}

export function invalidateIsAgent() {
  cachedUserId = null
  cachedValue = null
}

export function useIsAgent(): boolean {
  const userId = useAuthStore((state) => state.auth.user?.id ?? 0)
  const [isAgent, setIsAgent] = useState(
    cachedUserId === userId && cachedValue !== null ? cachedValue : false
  )

  useEffect(() => {
    if (!userId) {
      setIsAgent(false)
      return
    }
    let alive = true
    void resolveIsAgent(userId).then((value) => {
      if (alive) setIsAgent(value)
    })
    return () => {
      alive = false
    }
  }, [userId])

  return isAgent
}
