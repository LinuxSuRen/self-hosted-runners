import { onMounted, onUnmounted, ref } from 'vue'

// 视口宽度：用于表格次要列显隐、抽屉/对话框宽度。监听器在组件卸载时清理。
export function useViewport() {
  const width = ref(typeof window === 'undefined' ? 1280 : window.innerWidth)

  const update = () => {
    width.value = window.innerWidth
  }

  onMounted(() => {
    update()
    window.addEventListener('resize', update)
  })

  onUnmounted(() => {
    window.removeEventListener('resize', update)
  })

  return { width }
}
