import { createApp } from 'vue'

// EP 基础与暗色变量必须先于 App.vue（tokens/main.scss）注入，
// 避免 dev/prod 下 EP 的 :root 变量压掉自定义暗色令牌映射
import 'element-plus/theme-chalk/base.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import 'element-plus/es/components/loading/style/css'
import 'element-plus/es/components/message/style/css'
import 'element-plus/es/components/message-box/style/css'
import { ElLoading, ElMessage, ElMessageBox } from 'element-plus'
import {
  ArrowDown, Avatar, Briefcase, Clock, Collection, CollectionTag,
  Connection, Cpu, DataAnalysis, DataLine, Delete, Document, DocumentCopy,
  Edit, Expand, Filter, Fold, Folder, Grid, Hide, House, Key, List, Lock,
  Menu, Message, Monitor, Moon, Notebook, Odometer, Operation, Picture,
  Plus, Refresh, RefreshLeft, Search, Setting, Share, Sunny, SwitchButton,
  Tickets, Tools, User, UserFilled, View
} from '@element-plus/icons-vue'
import App from './App.vue'

// 主题初始化（默认暗色，可切换，写入 localStorage）
import '@/theme'

// 引入封装的router
import router from '@/router/index'

import '@/permission'
import { store } from '@/store/index'

// 路由守卫
import Bus from '@/utils/bus.js'

import { auth } from '@/directive/auth'

const app = createApp(App)

app.use(ElLoading)

const icons = {
  ArrowDown, Avatar, Briefcase, Clock, Collection, CollectionTag,
  Connection, Cpu, DataAnalysis, DataLine, Delete, Document, DocumentCopy,
  Edit, Expand, Filter, Fold, Folder, Grid, Hide, House, Key, List, Lock,
  Menu, Message, Monitor, Moon, Notebook, Odometer, Operation, Picture,
  Plus, Refresh, RefreshLeft, Search, Setting, Share, Sunny, SwitchButton,
  Tickets, Tools, User, UserFilled, View
}
for (const [key, icon] of Object.entries(icons)) {
  app.component(key, icon)
}

app.config.globalProperties.$loading = ElLoading.service
app.config.globalProperties.$message = ElMessage
app.config.globalProperties.$confirm = ElMessageBox.confirm

app.use(router)
app.use(store)
app.use(Bus)

// 按钮权限指令
auth(app)

// 新版本部署后旧页面懒加载分片 404 时自动刷新一次，避免白屏
window.addEventListener('vite:preloadError', () => {
  const key = 'gshark_chunk_reload_at'
  const last = Number(sessionStorage.getItem(key) || 0)
  if (Date.now() - last > 10000) {
    sessionStorage.setItem(key, String(Date.now()))
    window.location.reload()
  }
})

app.mount('#app')

export default app
