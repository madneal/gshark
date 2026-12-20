import { createApp } from 'vue'

// EP 样式必须先于 App.vue（其 style 块含 tokens/main.scss）注入，
// 否则 dev 下 EP 的 :root 变量会后加载而压掉令牌映射
import { setupElementPlus } from '@/plugins/element-plus'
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

setupElementPlus(app)

app.use(router)
app.use(store)
app.use(Bus)

// 按钮权限指令
auth(app)

app.mount('#app')

export default app
