import { ElMessageBox } from 'element-plus'

// 危险动作二次确认：取消（含关闭）不视为确认。
export async function confirmDanger({ title, message, confirmText = '确认执行' }) {
  try {
    await ElMessageBox.confirm(message, title, {
      confirmButtonText: confirmText,
      cancelButtonText: '取消',
      type: 'warning',
      closeOnClickModal: false,
    })
    return true
  } catch {
    return false
  }
}
