<template>
  <div id="app">
    <el-config-provider :locale="zhCn">
      <router-view></router-view>
    </el-config-provider>
  </div>
</template>

<script>
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import { checkDB } from "@/api/initdb"
export default {
  name: 'app',
  data() {
    return {
      zhCn
    }
  },
  async created(){
    await checkDB()
  }
}
</script>

<style lang="scss">
// 引入初始化样式
@import '@/style/main.scss';
@import '@/style/base.scss';
@import '@/style/mobile.scss';
#app {
  background: var(--gs-bg-page);
  height: 100vh;
  overflow: hidden;
}
</style>
