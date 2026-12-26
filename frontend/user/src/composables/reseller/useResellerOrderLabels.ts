import { useI18n } from 'vue-i18n'
import type { ResellerBadgeTone } from '../../components/reseller-console/ResellerStatusBadge.vue'
import { resellerOrderStatusTone, resellerProfitStatusKey } from '../../utils/resellerConsole'

/** 订单状态与利润状态的显示文案和颜色。 */
export const useResellerOrderLabels = () => {
  const { t, te } = useI18n()

  const statusLabel = (status?: string) => {
    if (!status) return '-'
    const key = `resellerConsole.orders.statusMap.${status}`
    return te(key) ? t(key) : status
  }
  const statusTone = (status?: string) => resellerOrderStatusTone(status) as ResellerBadgeTone

  const profitLabel = (status?: string) => t(`resellerConsole.orders.profit.${resellerProfitStatusKey(status)}`)
  const profitTone = (status?: string): ResellerBadgeTone => {
    if (status === 'credited') return 'success'
    if (status === 'pending') return 'warning'
    return 'neutral'
  }
  // 退款、取消的订单不再产生利润，金额划掉，避免被当成已赚到的钱。
  const profitAmountClass = (status?: string) =>
    status === 'credited' || status === 'pending' ? 'text-success' : 'text-muted-foreground line-through'

  return { statusLabel, statusTone, profitLabel, profitTone, profitAmountClass }
}
