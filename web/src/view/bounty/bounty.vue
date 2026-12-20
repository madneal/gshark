<template>
  <div class="bounty-page">
    <el-tabs v-model="activeTab" class="bounty-tabs" @tab-change="handleTabChange">
      <el-tab-pane label="已监控项目" name="monitored">
        <div class="search-term bounty-toolbar">
          <el-form :inline="true" :model="programQuery" class="toolbar-form">
            <el-form-item label="平台">
              <el-select v-model="programQuery.platform" clearable placeholder="全部平台" style="width: 145px" @change="loadPrograms(1)">
                <el-option v-for="item in platformOptions" :key="item.value" :label="item.label" :value="item.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="关键词">
              <el-input
                v-model="programQuery.query"
                clearable
                placeholder="项目名 / Handle / 域名"
                style="width: 240px"
                @keyup.enter="loadPrograms(1)"
              />
            </el-form-item>
            <el-form-item>
              <el-button type="primary" @click="loadPrograms(1)">查询</el-button>
            </el-form-item>
          </el-form>
          <div class="toolbar-actions">
            <span class="sub-text">启用中的项目会每 6 小时自动同步远端最新 Scope</span>
            <el-button type="primary" @click="activeTab = 'discover'">发现并导入项目</el-button>
          </div>
        </div>

        <el-table v-loading="programsLoading" :data="programs" border stripe style="width: 100%" empty-text="还没有监控中的项目，点击右上角「发现并导入项目」从 HackerOne / Bugcrowd / Intigriti / YesWeHack 添加">
          <el-table-column label="平台" width="115">
            <template #default="{ row }">
              <el-tag :type="platformTagType(row.platform)" size="small" effect="dark">
                {{ platformLabel(row.platform) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="项目" min-width="220">
            <template #default="{ row }">
              <div class="program-name-cell">
                <a v-if="row.url" :href="row.url" target="_blank" rel="noopener noreferrer" class="program-link">
                  {{ row.name }}
                </a>
                <span v-else class="program-title">{{ row.name }}</span>
                <div class="program-meta">
                  <span class="handle-text">{{ row.handle }}</span>
                  <el-tag v-if="row.offersBounties" type="success" size="small">有赏金</el-tag>
                  <el-tag v-else type="info" size="small">VDP</el-tag>
                  <el-tag v-if="row.isPrivate" type="warning" size="small">私密邀请</el-tag>
                </div>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="资产范围" min-width="250">
            <template #default="{ row }">
              <div class="target-tags">
                <el-tag
                  v-for="t in (row.targets || []).slice(0, 4)"
                  :key="t"
                  size="small"
                  type="info"
                >{{ t }}</el-tag>
                <el-tag v-if="(row.targets || []).length > 4" size="small" type="info">
                  +{{ row.targets.length - 4 }}
                </el-tag>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="扫描规则" width="125">
            <template #default="{ row }">
              <span>{{ row.activeRules || 0 }} / {{ row.ruleCount || 0 }}</span>
              <div class="sub-text">{{ presetLabel(row.preset) }}</div>
            </template>
          </el-table-column>
          <el-table-column label="扫描源" min-width="145">
            <template #default="{ row }">
              <span class="sub-text">{{ row.providers }}</span>
            </template>
          </el-table-column>
          <el-table-column label="最近同步" width="155">
            <template #default="{ row }">
              {{ row.lastSyncedAt ? formatDate(row.lastSyncedAt) : "--" }}
            </template>
          </el-table-column>
          <el-table-column label="启用" width="75">
            <template #default="{ row }">
              <el-switch :model-value="row.status" @change="(val) => handleSwitchStatus(row, val)" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="290" fixed="right">
            <template #default="{ row }">
              <el-button
                size="small"
                type="primary"
                :loading="syncingId === row.ID"
                @click="handleSync(row)"
              >同步</el-button>
              <el-button size="small" @click="goToResults(row)">结果</el-button>
              <el-button size="small" @click="openEditDialog(row)">编辑</el-button>
              <el-button
                v-if="row.submissionUrl || row.url"
                size="small"
                type="success"
                plain
                @click="openExternal(row.submissionUrl || row.url)"
              >提交</el-button>
              <el-button size="small" type="danger" plain @click="handleDelete(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>

        <el-pagination
          :current-page="programPage"
          :page-size="programPageSize"
          :page-sizes="[10, 20, 50]"
          :total="programTotal"
          layout="total, sizes, prev, pager, next, jumper"
          @current-change="(p) => loadPrograms(p)"
          @size-change="(s) => { programPageSize = s; loadPrograms(1); }"
        />
      </el-tab-pane>

      <el-tab-pane label="发现赏金项目" name="discover">
        <div class="search-term bounty-toolbar">
          <el-form :inline="true" :model="discoverQuery" class="toolbar-form">
            <el-form-item label="数据源">
              <el-radio-group v-model="discoverQuery.source" @change="loadDiscover(1, false)">
                <el-radio-button value="hackerone_public">HackerOne 公开库</el-radio-button>
                <el-radio-button value="hackerone_api">HackerOne API（含私密）</el-radio-button>
                <el-radio-button value="bugcrowd_public">Bugcrowd</el-radio-button>
                <el-radio-button value="intigriti_public">Intigriti</el-radio-button>
                <el-radio-button value="yeswehack_public">YesWeHack</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item label="搜索">
              <el-input
                v-model="discoverQuery.query"
                clearable
                placeholder="项目名 / Handle / 域名"
                style="width: 210px"
                @keyup.enter="loadDiscover(1, false)"
              />
            </el-form-item>
            <el-form-item>
              <el-checkbox v-model="discoverQuery.bountyOnly" @change="loadDiscover(1, false)">仅看有赏金</el-checkbox>
            </el-form-item>
            <el-form-item>
              <el-button type="primary" :loading="discoverLoading" @click="loadDiscover(1, false)">查询</el-button>
              <el-button :loading="discoverLoading" @click="loadDiscover(1, true)">刷新远端</el-button>
            </el-form-item>
          </el-form>
          <div class="toolbar-actions">
            <el-button link type="primary" @click="goToSystemConfig">
              {{ h1Configured ? "已配置 H1 API Token（去修改）" : "配置 HackerOne API Token" }}
            </el-button>
          </div>
        </div>

        <el-alert
          v-if="discoverError"
          :title="discoverError"
          type="warning"
          show-icon
          :closable="false"
          class="discover-alert"
        />

        <el-table v-loading="discoverLoading" :data="discoveredList" border stripe style="width: 100%" empty-text="没有匹配到赏金项目">
          <el-table-column label="项目" min-width="230">
            <template #default="{ row }">
              <div class="program-name-cell">
                <a :href="row.url" target="_blank" rel="noopener noreferrer" class="program-link">
                  {{ row.name }}
                </a>
                <div class="program-meta">
                  <el-tag :type="platformTagType(row.platform)" size="small" effect="dark">
                    {{ platformLabel(row.platform) }}
                  </el-tag>
                  <span class="handle-text">{{ row.handle }}</span>
                  <el-tag v-if="row.offersBounties" type="success" size="small">有赏金</el-tag>
                  <el-tag v-else type="info" size="small">VDP</el-tag>
                  <el-tag v-if="row.isPrivate" type="warning" size="small">私密邀请</el-tag>
                </div>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="资产预览" min-width="320">
            <template #default="{ row }">
              <div v-if="row.targets && row.targets.length" class="target-tags">
                <el-tag v-for="t in row.targets.slice(0, 5)" :key="t" size="small" type="info">{{ t }}</el-tag>
                <el-tag v-if="row.targets.length > 5" size="small" type="info">+{{ row.targets.length - 5 }}</el-tag>
              </div>
              <span v-else class="sub-text">点击「导入并监控」自动通过 H1 API 拉取全部 Scope</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="100">
            <template #default="{ row }">
              <el-tag v-if="row.imported" type="success" size="small" effect="dark">已监控</el-tag>
              <el-tag v-else type="info" size="small">未导入</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="200" fixed="right">
            <template #default="{ row }">
              <el-button
                size="small"
                :type="row.imported ? 'default' : 'primary'"
                @click="openImportDialog(row)"
              >{{ row.imported ? "更新并同步" : "导入并监控" }}</el-button>
              <el-button size="small" link type="primary" @click="openExternal(row.submissionUrl || row.url)">
                提交页
              </el-button>
            </template>
          </el-table-column>
        </el-table>

        <el-pagination
          :current-page="discoverPage"
          :page-size="discoverPageSize"
          :page-sizes="[10, 20, 50]"
          :total="discoverTotal"
          layout="total, sizes, prev, pager, next, jumper"
          @current-change="(p) => loadDiscover(p, false)"
          @size-change="(s) => { discoverPageSize = s; loadDiscover(1, false); }"
        />
      </el-tab-pane>
    </el-tabs>

    <!-- Edit Monitored Program Dialog -->
    <el-dialog v-model="editDialogVisible" title="编辑项目监控配置" width="640px">
      <el-form :model="editForm" label-width="100px">
        <el-form-item label="项目名称">
          <el-input v-model="editForm.name" />
        </el-form-item>
        <el-form-item label="提交页 URL">
          <el-input v-model="editForm.submissionUrl" />
        </el-form-item>
        <el-form-item label="资产列表" required>
          <div class="targets-editor">
            <div class="target-tags">
              <el-tag
                v-for="(t, idx) in editForm.targets"
                :key="t"
                closable
                size="small"
                @close="editForm.targets.splice(idx, 1)"
              >{{ t }}</el-tag>
            </div>
            <div class="manual-add-row">
              <el-input
                v-model="newTargetInput"
                size="small"
                placeholder="补充域名或组织，回车添加"
                style="width: 260px"
                @keyup.enter="appendManualTarget"
              />
              <el-button size="small" @click="appendManualTarget">添加</el-button>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="扫描源">
          <el-checkbox-group v-model="editForm.providerList">
            <el-checkbox v-for="p in providerOptions" :key="p.value" :value="p.value">{{ p.label }}</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="规则模板">
          <el-radio-group v-model="editForm.preset">
            <el-radio value="bounty">实战高危（云密钥 + 敏感凭据 + 正则降噪）</el-radio>
            <el-radio value="cloud">仅云密钥（AKIA / LTAI / AKID）</el-radio>
            <el-radio value="minimal">原样单条</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingEdit" @click="submitEditForm">保存并同步规则</el-button>
      </template>
    </el-dialog>

    <!-- Import Program Dialog -->
    <el-dialog v-model="importDialogVisible" title="导入项目并生成监控规则" width="560px">
      <div v-if="selectedProgram" class="h1-import-summary">
        <p>
          <el-tag :type="platformTagType(selectedProgram.platform)" size="small" effect="dark" style="margin-right: 6px">
            {{ platformLabel(selectedProgram.platform) }}
          </el-tag>
          <strong>{{ selectedProgram.name }}</strong>
          <span class="handle-text"> ({{ selectedProgram.handle }})</span>
        </p>
        <p class="sub-text">
          {{ selectedProgram.targets && selectedProgram.targets.length ? `已识别 ${selectedProgram.targets.length} 个有效资产` : "导入时将自动通过 HackerOne API 拉取最新结构化 Scope" }}
        </p>
      </div>
      <el-form :model="importForm" label-width="90px">
        <el-form-item label="扫描源">
          <el-checkbox-group v-model="importForm.providerList">
            <el-checkbox v-for="p in providerOptions" :key="p.value" :value="p.value">{{ p.label }}</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="规则模板">
          <el-radio-group v-model="importForm.preset">
            <el-radio value="bounty">实战高危</el-radio>
            <el-radio value="cloud">仅云密钥</el-radio>
            <el-radio value="minimal">原样单条</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="importDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="importing" @click="confirmImport">确认导入并同步规则</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script>
import {
  discoverBountyPrograms,
  getBountyProgramList,
  createBountyProgram,
  updateBountyProgram,
  syncBountyProgram,
  switchBountyProgramStatus,
  deleteBountyProgram,
} from "@/api/bounty";
import { formatDate } from "@/utils/date";

const DEFAULT_PROVIDERS = ["github", "postman", "sourcegraph"];

export default {
  name: "BountyPrograms",
  data() {
    return {
      activeTab: "monitored",
      platformOptions: [
        { label: "HackerOne", value: "hackerone" },
        { label: "Bugcrowd", value: "bugcrowd" },
        { label: "Intigriti", value: "intigriti" },
        { label: "YesWeHack", value: "yeswehack" },
      ],
      providerOptions: [
        { label: "GitHub 代码", value: "github" },
        { label: "Postman", value: "postman" },
        { label: "Sourcegraph", value: "sourcegraph" },
        { label: "GitLab", value: "gitlab" },
        { label: "GitHub Issues", value: "github_issue" },
        { label: "Gists", value: "gist" },
        { label: "子域名扫描", value: "domain" },
      ],
      programsLoading: false,
      programs: [],
      programQuery: { platform: "", query: "" },
      programPage: 1,
      programPageSize: 20,
      programTotal: 0,
      syncingId: null,

      discoverLoading: false,
      discoverLoaded: false,
      discoveredList: [],
      discoverError: "",
      h1Configured: false,
      discoverQuery: {
        source: "hackerone_public",
        query: "",
        bountyOnly: true,
      },
      discoverPage: 1,
      discoverPageSize: 20,
      discoverTotal: 0,

      editDialogVisible: false,
      savingEdit: false,
      newTargetInput: "",
      editForm: {
        ID: 0,
        name: "",
        url: "",
        submissionUrl: "",
        offersBounties: true,
        targets: [],
        providerList: [...DEFAULT_PROVIDERS],
        preset: "bounty",
        status: true,
      },

      importDialogVisible: false,
      importing: false,
      selectedProgram: null,
      importForm: {
        providerList: [...DEFAULT_PROVIDERS],
        preset: "bounty",
      },
    };
  },
  async created() {
    await this.loadPrograms(1);
  },
  methods: {
    formatDate,
    platformLabel(p) {
      return {
        hackerone: "HackerOne",
        bugcrowd: "Bugcrowd",
        intigriti: "Intigriti",
        yeswehack: "YesWeHack",
      }[p] || p;
    },
    platformTagType(p) {
      return {
        hackerone: "primary",
        bugcrowd: "warning",
        intigriti: "success",
        yeswehack: "danger",
      }[p] || "info";
    },
    presetLabel(preset) {
      return {
        bounty: "实战高危",
        cloud: "仅云密钥",
        minimal: "原样单条",
      }[preset] || preset;
    },
    openExternal(url) {
      if (url) window.open(url, "_blank", "noopener,noreferrer");
    },
    goToSystemConfig() {
      this.$router.push({ name: "system" });
    },
    goToResults(row) {
      this.$router.push({
        name: "code",
        query: { programId: String(row.ID), programName: row.name },
      });
    },
    handleTabChange(name) {
      if (name === "discover" && !this.discoverLoaded) {
        this.loadDiscover(1, false);
      }
    },
    async loadPrograms(page = this.programPage) {
      this.programsLoading = true;
      try {
        const res = await getBountyProgramList({
          page,
          pageSize: this.programPageSize,
          platform: this.programQuery.platform,
          query: this.programQuery.query,
        });
        if (res.code === 0) {
          this.programs = res.data.list || [];
          this.programTotal = res.data.total || 0;
          this.programPage = res.data.page || page;
        }
      } finally {
        this.programsLoading = false;
      }
    },
    async loadDiscover(page = this.discoverPage, refresh = false) {
      this.discoverLoading = true;
      this.discoverError = "";
      try {
        const res = await discoverBountyPrograms({
          source: this.discoverQuery.source,
          query: this.discoverQuery.query,
          bountyOnly: this.discoverQuery.bountyOnly,
          refresh,
          page,
          pageSize: this.discoverPageSize,
        });
        this.discoverLoaded = true;
        if (res.code === 0) {
          this.discoveredList = res.data.list || [];
          this.discoverTotal = res.data.total || 0;
          this.discoverPage = res.data.page || page;
          this.h1Configured = Boolean(res.data.h1Configured);
        } else {
          this.discoveredList = [];
          this.discoverTotal = 0;
          if (res.data && typeof res.data.h1Configured === "boolean") {
            this.h1Configured = res.data.h1Configured;
          }
          this.discoverError = res.msg || "拉取赏金项目失败";
        }
      } catch (e) {
        this.discoverError = "拉取赏金项目请求失败，请检查服务端网络";
      } finally {
        this.discoverLoading = false;
      }
    },
    openEditDialog(row) {
      this.newTargetInput = "";
      const providerList = (row.providers || "")
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      this.editForm = {
        ID: row.ID,
        name: row.name,
        url: row.url || "",
        submissionUrl: row.submissionUrl || "",
        offersBounties: Boolean(row.offersBounties),
        targets: [...(row.targets || [])],
        providerList: providerList.length ? providerList : [...DEFAULT_PROVIDERS],
        preset: row.preset || "bounty",
        status: Boolean(row.status),
      };
      this.editDialogVisible = true;
    },
    appendManualTarget() {
      const val = this.newTargetInput.trim();
      if (!val) return;
      if (!this.editForm.targets.includes(val)) {
        this.editForm.targets.push(val);
      }
      this.newTargetInput = "";
    },
    async submitEditForm() {
      if (!this.editForm.targets.length) {
        this.$message.warning("资产列表不能为空");
        return;
      }
      if (!this.editForm.providerList.length) {
        this.$message.warning("请至少选择一个扫描源");
        return;
      }
      this.savingEdit = true;
      try {
        const res = await updateBountyProgram({
          ID: this.editForm.ID,
          name: this.editForm.name,
          url: this.editForm.url,
          submissionUrl: this.editForm.submissionUrl,
          offersBounties: this.editForm.offersBounties,
          targets: this.editForm.targets,
          providers: this.editForm.providerList.join(","),
          preset: this.editForm.preset,
          status: this.editForm.status,
          syncNow: true,
        });
        if (res.code === 0) {
          const d = res.data || {};
          this.$message.success(`同步完成：新增 ${d.created || 0} 条规则，更新 ${d.updated || 0} 条，停用 ${d.disabled || 0} 条`);
          this.editDialogVisible = false;
          await this.loadPrograms(1);
        }
      } finally {
        this.savingEdit = false;
      }
    },
    openImportDialog(row) {
      this.selectedProgram = row;
      this.importForm = {
        providerList: [...DEFAULT_PROVIDERS],
        preset: "bounty",
      };
      this.importDialogVisible = true;
    },
    async confirmImport() {
      if (!this.selectedProgram) return;
      if (!this.importForm.providerList.length) {
        this.$message.warning("请至少选择一个扫描源");
        return;
      }
      this.importing = true;
      try {
        const res = await createBountyProgram({
          platform: this.selectedProgram.platform,
          handle: this.selectedProgram.handle,
          name: this.selectedProgram.name,
          url: this.selectedProgram.url,
          submissionUrl: this.selectedProgram.submissionUrl,
          offersBounties: this.selectedProgram.offersBounties,
          isPrivate: this.selectedProgram.isPrivate,
          targets: this.selectedProgram.targets || [],
          providers: this.importForm.providerList.join(","),
          preset: this.importForm.preset,
          status: true,
          syncNow: true,
          fetchRemote: this.discoverQuery.source === "hackerone_api" || !(this.selectedProgram.targets && this.selectedProgram.targets.length),
        });
        if (res.code === 0) {
          const d = res.data || {};
          this.$message.success(
            `已导入 ${this.selectedProgram.name}（${d.totalTargets || 0} 个资产，新增 ${d.created || 0} 条规则）`
          );
          this.importDialogVisible = false;
          this.selectedProgram.imported = true;
          await this.loadPrograms(1);
        }
      } finally {
        this.importing = false;
      }
    },
    async handleSync(row) {
      this.syncingId = row.ID;
      try {
        const res = await syncBountyProgram({
          ID: row.ID,
          fetchRemote: true,
        });
        if (res.code === 0) {
          const d = res.data || {};
          this.$message.success(
            `同步完成：${d.totalTargets || 0} 个资产，新增 ${d.created || 0} 条规则，更新 ${d.updated || 0} 条，停用 ${d.disabled || 0} 条`
          );
          await this.loadPrograms();
        }
      } finally {
        this.syncingId = null;
      }
    },
    async handleSwitchStatus(row, status) {
      const res = await switchBountyProgramStatus({ ID: row.ID, status });
      if (res.code === 0) {
        row.status = status;
        this.$message.success(status ? "已启用项目及关联规则" : "已暂停项目及关联规则");
        await this.loadPrograms();
      }
    },
    handleDelete(row) {
      this.$confirm(
        `确定删除项目「${row.name}」并同步清理它生成的扫描规则吗？`,
        "删除项目",
        {
          confirmButtonText: "删除项目及规则",
          cancelButtonText: "取消",
          type: "warning",
        }
      )
        .then(async () => {
          const res = await deleteBountyProgram({ ID: row.ID, deleteRules: true });
          if (res.code === 0) {
            this.$message.success("删除成功");
            await this.loadPrograms();
          }
        })
        .catch(() => {});
    },
  },
};
</script>

<style scoped lang="scss">
.bounty-page {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.bounty-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.toolbar-form :deep(.el-form-item) {
  margin-bottom: 0;
}

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 12px;
}

.program-name-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.program-link {
  font-weight: 600;
  color: var(--el-color-primary);
  text-decoration: none;

  &:hover {
    text-decoration: underline;
  }
}

.program-title {
  font-weight: 600;
}

.program-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
}

.handle-text {
  font-size: 12px;
  opacity: 0.72;
}

.sub-text {
  font-size: 12px;
  opacity: 0.72;
}

.target-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.discover-alert {
  margin-bottom: 12px;
}

.targets-editor {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.manual-add-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.h1-import-summary {
  margin-bottom: 14px;
  padding: 10px 12px;
  border-radius: 6px;
  border: 1px solid var(--el-border-color-lighter);

  p {
    margin: 0 0 4px;
    &:last-child {
      margin-bottom: 0;
    }
  }
}
</style>
