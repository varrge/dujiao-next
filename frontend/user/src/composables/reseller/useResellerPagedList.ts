import { reactive, ref, type Ref } from 'vue'

type PagedResponse = { data: { data?: unknown; pagination?: Partial<{ page: number; page_size: number; total: number; total_page: number }> } }

/** 工作台分页列表：失败时保留错误信息，避免被误显示成「暂无数据」。 */
export const useResellerPagedList = <T>(fetchPage: (params: Record<string, unknown>) => Promise<PagedResponse>) => {
  const loading = ref(false)
  const error = ref('')
  const rows = ref([]) as Ref<T[]>
  const pagination = reactive({ page: 1, page_size: 20, total: 0, total_page: 1 })

  const load = async (params: Record<string, unknown> = {}) => {
    loading.value = true
    error.value = ''
    try {
      const response = await fetchPage({ page: pagination.page, page_size: pagination.page_size, ...params })
      rows.value = (response.data.data as T[] | undefined) || []
      Object.assign(pagination, response.data.pagination)
    } catch (err) {
      error.value = err instanceof Error && err.message ? err.message : 'error'
    } finally {
      loading.value = false
    }
  }

  return { loading, error, rows, pagination, load }
}
