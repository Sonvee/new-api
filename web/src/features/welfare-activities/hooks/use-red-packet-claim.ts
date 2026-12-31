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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { useRef } from 'react'

import { useCountdown } from '@/hooks/use-countdown'
import { getSelf } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import {
  getServerErrorStatus,
  requireServerSuccess,
} from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { claimWelfareIssue, welfareKeys } from '../api'
import type { WelfareCurrent } from '../types'

/** 前端即时防连点只改善交互；每期唯一领取及余额原子性由服务端负责。 */
export function useRedPacketClaim() {
  const queryClient = useQueryClient()
  const inFlight = useRef(false)
  const { isActive: coolingDown, start: startCooldown } = useCountdown()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const mutation = useMutation({
    mutationFn: claimWelfareIssue,
    retry: false,
    onSuccess: ({ claim }) => {
      queryClient.setQueryData<WelfareCurrent>(
        [...welfareKeys.current, userId],
        (current) => {
          if (current?.issue?.issue_no === claim.issue_no) {
            return { ...current, issue: { ...current.issue, claim } }
          }
          if (current?.upcoming?.issue_no === claim.issue_no) {
            return { ...current, upcoming: { ...current.upcoming, claim } }
          }
          return current
        }
      )
      // 只标记数据已过期；领取结果立刻可见，不让每次成功都重刷整个历史。
      void queryClient.invalidateQueries({
        queryKey: welfareKeys.all,
        refetchType: 'none',
      })
      void queryClient.invalidateQueries({
        queryKey: ['billing-records', 'ledger'],
        refetchType: 'none',
      })
      // 余额仍以服务端为准，但错开读取时间，也不让余额请求阻塞领取结果。
      window.setTimeout(() => {
        if (!userId || useAuthStore.getState().auth.user?.id !== userId) return
        void getSelf()
          .then((response) => {
            const result = requireServerSuccess(response)
            const auth = useAuthStore.getState().auth
            if (auth.user?.id === userId && result.data?.id === userId) {
              auth.setUser({ ...auth.user, quota: result.data.quota })
            }
          })
          .catch(handleServerError)
      }, 1500 + Math.random() * 3500)
    },
    onError: (error) => {
      const status = getServerErrorStatus(error)
      if (status === 429 || status === 503) {
        const retryAfter = isAxiosError(error)
          ? error.response?.headers['retry-after']
          : undefined
        let seconds = 2
        if (typeof retryAfter === 'string' && retryAfter.trim()) {
          const delay = Number(retryAfter)
          if (Number.isSafeInteger(delay) && delay >= 0) {
            seconds = delay
          } else {
            const date = Date.parse(retryAfter)
            if (Number.isFinite(date)) {
              seconds = Math.max(0, Math.ceil((date - Date.now()) / 1000))
            }
          }
        }
        startCooldown(seconds + 1 + Math.floor(Math.random() * 4))
        return
      }
      handleServerError(error)
    },
    onSettled: () => {
      inFlight.current = false
    },
  })
  const claimIssue = (issueNo: number): void => {
    if (inFlight.current || mutation.isPending || coolingDown) return
    inFlight.current = true
    mutation.mutate(issueNo)
  }
  return { mutation, claimIssue, coolingDown }
}
