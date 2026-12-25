<template>
  <div class="scan-log-page">
    <section class="scan-summary">
      <div class="summary-copy">
        <span class="summary-label">当前扫描周期</span>
        <strong>{{ shortCycleId(overview.cycleId) }}</strong>
        <span class="last-activity">最近活动 {{ formatDate(overview.lastActivityAt) || "--" }}</span>
      </div>
      <div class="summary-progress">
        <div class="progress-meta">
          <span>{{ overview.completed || 0 }}/{{ overview.total || providerOrder.length }} 已完成</span>
          <span>{{ overview.progress || 0 }}%</span>
        </div>
        <el-progress
          :percentage="overview.progress || 0"
          :stroke-width="8"
          :show-text="false"
          :status="overview.abnormal > 0 ? 'exception' : undefined"
        />
      </div>
      <div class="summary-metrics">
        <div>
          <span>运行中</span>
          <strong>{{ overview.running || 0 }}</strong>
        </div>
        <div>
          <span>异常</span>
          <strong :class="{ danger: overview.abnormal > 0 }">{{ overview.abnormal || 0 }}</strong>
        </div>
      </div>
    </section>

    <section class="provider-grid" aria-label="扫描任务状态">
      <article v-for="provider in providerStates" :key="provider.provider" class="provider-card">
        <header>
          <span class="provider-name">{{ providerLabel(provider.provider) }}</span>
          <el-tag :type="statusTagType(provider)" effect="dark" size="small">
            {{ statusLabel(provider) }}
          </el-tag>
        </header>
        <p>{{ provider.message || "等待扫描数据" }}</p>
        <footer>
          <span>{{ providerTime(provider) }}</span>
          <span v-if="provider.durationMs">{{ formatDuration(provider.durationMs) }}</span>
        </footer>
      </article>
    </section>

    <div class="search-term scan-toolbar">
      <el-form :inline="true" :model="searchInfo">
        <el-form-item label="平台">
          <el-select v-model="searchInfo.provider" clearable placeholder="全部平台" style="width: 150px">
            <el-option
              v-for="provider in providerOrder"
              :key="provider"
              :label="providerLabel(provider)"
              :value="provider"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="searchInfo.status" clearable placeholder="全部状态" style="width: 150px">
            <el-option v-for="status in statusOptions" :key="status.value" :label="status.label" :value="status.value" />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :icon="Search" @click="applyFilters">查询</el-button>
          <el-tooltip content="重置筛选" placement="top">
            <el-button :icon="RefreshLeft" circle aria-label="重置筛选" @click="resetFilters" />
          </el-tooltip>
        </el-form-item>
      </el-form>
      <div class="toolbar-actions">
        <button
          type="button"
          class="live-pill"
          :class="{ 'is-active': autoRefresh, 'is-syncing': silentRefreshing }"
          :title="autoRefresh ? '点击暂停自动刷新（每 5 秒静默更新）' : '点击开启自动刷新'"
          @click="toggleAutoRefresh"
        >
          <span class="live-dot" aria-hidden="true" />
          <span class="live-label">{{ autoRefresh ? "自动刷新 · 5s" : "自动刷新已暂停" }}</span>
          <span v-if="lastSyncedText" class="live-time">{{ lastSyncedText }}</span>
        </button>
        <el-tooltip content="立即刷新" placement="top">
          <el-button
            :icon="Refresh"
            circle
            size="small"
            :loading="loading"
            aria-label="立即刷新"
            @click="refreshAll({ silent: false })"
          />
        </el-tooltip>
      </div>
    </div>

    <el-table v-loading="loading" :data="tableData" border stripe style="width: 100%">
      <el-table-column label="开始时间" min-width="170">
        <template #default="scope">{{ formatDate(scope.row.startedAt || scope.row.CreatedAt) }}</template>
      </el-table-column>
      <el-table-column label="平台" min-width="110">
        <template #default="scope">{{ providerLabel(scope.row.provider) }}</template>
      </el-table-column>
      <el-table-column label="状态" min-width="110">
        <template #default="scope">
          <el-tag :type="statusTagType(scope.row)" effect="dark" size="small">
            {{ statusLabel(scope.row) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="耗时" min-width="100">
        <template #default="scope">{{ formatDuration(scope.row.durationMs) }}</template>
      </el-table-column>
      <el-table-column label="周期" min-width="130">
        <template #default="scope">
          <span class="cycle-id" :title="scope.row.cycleId">{{ shortCycleId(scope.row.cycleId) }}</span>
        </template>
      </el-table-column>
      <el-table-column label="信息" prop="message" min-width="320" show-overflow-tooltip />
      <el-table-column label="最近心跳" min-width="170">
        <template #default="scope">{{ formatDate(scope.row.heartbeatAt) || "--" }}</template>
      </el-table-column>
    </el-table>

    <el-pagination
      :current-page="page"
      :page-size="pageSize"
      :page-sizes="[10, 30, 50, 100]"
      :total="total"
      layout="total, sizes, prev, pager, next, jumper"
      @current-change="handleCurrentChange"
      @size-change="handleSizeChange"
    />
  </div>
</template>

<script>
import { markRaw } from "vue";
import { Refresh, RefreshLeft, Search } from "@element-plus/icons-vue";
import { getScanLogList, getScanLogOverview } from "@/api/scanLog";
import { formatDate } from "@/utils/date";

const EMPTY_OVERVIEW = {
  cycleId: "",
  logs: [],
  total: 0,
  completed: 0,
  running: 0,
  abnormal: 0,
  progress: 0,
  lastActivityAt: null,
};

export default {
  name: "ScanLog",
  data() {
    return {
      Refresh: markRaw(Refresh),
      RefreshLeft: markRaw(RefreshLeft),
      Search: markRaw(Search),
      providerOrder: ["gitlab", "sourcegraph", "github", "gobuster", "postman"],
      statusOptions: [
        { value: "pending", label: "排队中" },
        { value: "running", label: "运行中" },
        { value: "success", label: "成功" },
        { value: "skipped", label: "已跳过" },
        { value: "failed", label: "失败" },
        { value: "timeout", label: "超时" },
        { value: "interrupted", label: "已中断" },
      ],
      overview: { ...EMPTY_OVERVIEW },
      searchInfo: { provider: "", status: "" },
      tableData: [],
      page: 1,
      pageSize: 30,
      total: 0,
      loading: false,
      silentRefreshing: false,
      autoRefresh: true,
      lastSyncedAt: null,
      timer: null,
    };
  },
  computed: {
    lastSyncedText() {
      if (!this.lastSyncedAt) return "";
      const d = this.lastSyncedAt;
      const pad = (n) => String(n).padStart(2, "0");
      return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
    },
    providerStates() {
      const logs = new Map((this.overview.logs || []).map((item) => [item.provider, item]));
      return this.providerOrder.map((provider) => logs.get(provider) || {
        provider,
        status: "pending",
        message: "等待扫描数据",
      });
    },
  },
  methods: {
    formatDate,
    providerLabel(provider) {
      const labels = {
        gitlab: "GitLab",
        sourcegraph: "Sourcegraph",
        searchcode: "Searchcode",
        github: "GitHub",
        gobuster: "Domain",
        postman: "Postman",
      };
      return labels[provider] || provider || "--";
    },
    statusLabel(item) {
      if (item.stale) return "心跳异常";
      const option = this.statusOptions.find((status) => status.value === item.status);
      return option ? option.label : item.status || "未知";
    },
    statusTagType(item) {
      if (item.stale || ["failed", "timeout", "interrupted"].includes(item.status)) return "danger";
      if (item.status === "success") return "success";
      if (item.status === "running") return "primary";
      if (item.status === "skipped") return "info";
      return "warning";
    },
    shortCycleId(cycleId) {
      return cycleId ? cycleId.slice(0, 8) : "--";
    },
    formatDuration(durationMs) {
      if (!durationMs) return "--";
      if (durationMs < 1000) return `${durationMs} ms`;
      if (durationMs < 60000) return `${(durationMs / 1000).toFixed(1)} s`;
      const minutes = Math.floor(durationMs / 60000);
      const seconds = Math.floor((durationMs % 60000) / 1000);
      return `${minutes}m ${seconds}s`;
    },
    providerTime(provider) {
      if (provider.status === "running") return `心跳 ${formatDate(provider.heartbeatAt) || "--"}`;
      return formatDate(provider.finishedAt || provider.CreatedAt) || "--";
    },
    async refreshAll({ silent = false } = {}) {
      if (this.loading || this.silentRefreshing) return;
      if (silent) {
        this.silentRefreshing = true;
      } else {
        this.loading = true;
      }
      try {
        const reqCfg = silent ? { hideErrorMessage: true } : {};
        const [overviewRes, listRes] = await Promise.all([
          getScanLogOverview(reqCfg),
          getScanLogList(
            {
              page: this.page,
              pageSize: this.pageSize,
              ...this.searchInfo,
            },
            reqCfg
          ),
        ]);
        if (overviewRes?.code === 0) this.overview = overviewRes.data || { ...EMPTY_OVERVIEW };
        if (listRes?.code === 0) {
          this.tableData = listRes.data.list || [];
          this.total = listRes.data.total || 0;
          this.page = listRes.data.page || this.page;
          this.pageSize = listRes.data.pageSize || this.pageSize;
        }
        if (overviewRes?.code === 0 || listRes?.code === 0) {
          this.lastSyncedAt = new Date();
        }
      } finally {
        this.loading = false;
        this.silentRefreshing = false;
      }
    },
    toggleAutoRefresh() {
      this.autoRefresh = !this.autoRefresh;
      this.syncTimer();
      if (this.autoRefresh) {
        this.refreshAll({ silent: true });
      }
    },
    applyFilters() {
      this.page = 1;
      this.refreshAll({ silent: false });
    },
    resetFilters() {
      this.searchInfo = { provider: "", status: "" };
      this.page = 1;
      this.refreshAll({ silent: false });
    },
    handleCurrentChange(page) {
      this.page = page;
      this.refreshAll({ silent: false });
    },
    handleSizeChange(pageSize) {
      this.pageSize = pageSize;
      this.page = 1;
      this.refreshAll({ silent: false });
    },
    stopTimer() {
      if (this.timer) {
        clearInterval(this.timer);
        this.timer = null;
      }
    },
    syncTimer() {
      this.stopTimer();
      if (!this.autoRefresh || document.hidden) return;
      this.timer = setInterval(() => {
        if (!document.hidden) {
          this.refreshAll({ silent: true });
        }
      }, 5000);
    },
    handleVisibilityChange() {
      if (document.hidden) {
        this.stopTimer();
      } else if (this.autoRefresh) {
        this.refreshAll({ silent: true });
        this.syncTimer();
      }
    },
  },
  created() {
    this.refreshAll({ silent: false });
    this.syncTimer();
    document.addEventListener("visibilitychange", this.handleVisibilityChange);
  },
  activated() {
    if (this.autoRefresh) {
      this.refreshAll({ silent: true });
      this.syncTimer();
    }
  },
  deactivated() {
    this.stopTimer();
  },
  beforeUnmount() {
    this.stopTimer();
    document.removeEventListener("visibilitychange", this.handleVisibilityChange);
  },
};
</script>

<style scoped>
.scan-log-page {
  min-width: 0;
}

.scan-summary {
  display: grid;
  grid-template-columns: minmax(220px, 0.8fr) minmax(280px, 1.4fr) auto;
  gap: 28px;
  align-items: center;
  padding: 18px 2px 20px;
  border-bottom: 1px solid var(--el-border-color);
}

.summary-copy,
.summary-progress {
  min-width: 0;
}

.summary-copy {
  display: grid;
  gap: 4px;
}

.summary-label,
.last-activity,
.progress-meta,
.summary-metrics span,
.provider-card footer {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}

.summary-copy strong {
  font-size: 22px;
  letter-spacing: 0;
}

.progress-meta {
  display: flex;
  justify-content: space-between;
  margin-bottom: 8px;
}

.summary-metrics {
  display: flex;
  gap: 28px;
}

.summary-metrics div {
  display: grid;
  gap: 2px;
  min-width: 58px;
}

.summary-metrics strong {
  font-size: 24px;
  font-variant-numeric: tabular-nums;
}

.summary-metrics strong.danger {
  color: var(--el-color-danger);
}

.provider-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(150px, 1fr));
  gap: 12px;
  margin: 18px 0;
}

.provider-card {
  min-width: 0;
  padding: 14px;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
  background: var(--el-bg-color-overlay);
}

.provider-card header,
.provider-card footer,
.scan-toolbar,
.toolbar-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.provider-name {
  overflow: hidden;
  font-weight: 600;
  text-overflow: ellipsis;
}

.provider-card p {
  height: 40px;
  margin: 12px 0;
  overflow: hidden;
  color: var(--el-text-color-regular);
  font-size: 13px;
  line-height: 20px;
}

.provider-card footer span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.scan-toolbar {
  flex-wrap: wrap;
}

.scan-toolbar :deep(.el-form-item) {
  margin-bottom: 0;
}

.toolbar-actions {
  color: var(--el-text-color-secondary);
  font-size: 13px;
}

.live-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 12px;
  border: 1px solid var(--el-border-color);
  border-radius: 999px;
  background: var(--el-bg-color-overlay);
  color: var(--el-text-color-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: border-color 0.2s ease, color 0.2s ease, background-color 0.2s ease;
}

.live-pill:hover {
  border-color: var(--el-color-primary);
  color: var(--el-text-color-primary);
}

.live-pill.is-active {
  border-color: color-mix(in srgb, var(--el-color-success) 45%, var(--el-border-color));
  color: var(--el-text-color-primary);
}

.live-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--el-text-color-placeholder);
  flex-shrink: 0;
}

.live-pill.is-active .live-dot {
  background: var(--el-color-success);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--el-color-success) 22%, transparent);
}

.live-pill.is-syncing .live-dot {
  animation: live-pulse 1s ease-in-out infinite;
}

.live-time {
  padding-left: 6px;
  border-left: 1px solid var(--el-border-color-lighter);
  color: var(--el-text-color-secondary);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-variant-numeric: tabular-nums;
}

@keyframes live-pulse {
  0%, 100% {
    opacity: 1;
    transform: scale(1);
  }
  50% {
    opacity: 0.45;
    transform: scale(0.82);
  }
}

.cycle-id {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

@media (max-width: 1100px) {
  .provider-grid {
    grid-template-columns: repeat(3, minmax(160px, 1fr));
  }
}

@media (max-width: 760px) {
  .scan-summary {
    grid-template-columns: 1fr;
    gap: 16px;
  }

  .provider-grid {
    grid-template-columns: 1fr;
  }

  .summary-metrics {
    justify-content: flex-start;
  }

  .scan-toolbar,
  .toolbar-actions {
    align-items: flex-start;
  }
}
</style>
