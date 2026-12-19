<template>
  <div class="bounty-page">
    <el-tabs v-model="activeTab" class="bounty-tabs" @tab-change="handleTabChange">
      <el-tab-pane label="已监控项目" name="monitored">
        <div class="search-term bounty-toolbar">
          <el-form :inline="true" :model="programQuery" class="toolbar-form">
            <el-form-item label="平台">
              <el-select v-model="programQuery.platform" clearable placeholder="全部平台" style="width: 140px">
                <el-option v-for="item in platformOptions" :key="item.value" :label="item.label" :value="item.value" />
              </el-select>
            </el-form-item>
            <el-form-item label="关键词">
              <el-input
                v-model="programQuery.query"
                clearable
                placeholder="项目名 / Handle / 域名"
                style="width: 220px"
                @keyup.enter="loadPrograms(1)"
              />
            </el-form-item>
            <el-form-item>
              <el-button type="primary" @click="loadPrograms(1)">查询</el-button>
            </el-form-item>
          </el-form>
          <div class="toolbar-actions">
            <el-button type="primary" @click="openCreateDialog">粘贴导入国内众测 / 自定义</el-button>
            <el-button @click="activeTab = 'discover'">发现 HackerOne 项目</el-button>
          </div>
        </div>

        <el-table v-loading="programsLoading" :data="programs" border stripe style="width: 100%" empty-text="还没有监控中的众测项目，可从 HackerOne 导入或直接粘贴国内众测范围">
          <el-table-column label="平台" width="115">
            <template #default="{ row }">
              <el-tag :type="platformTagType(row.platform)" size="small" effect="dark">
                {{ platformLabel(row.platform) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column label="项目" min-width="200">
            <template #default="{ row }">
              <div class="program-name-cell">
                <a v-if="row.url" :href="row.url" target="_blank" rel="noopener noreferrer" class="program-link">
                  {{ row.name }}
                </a>
                <span v-else class="program-title">{{ row.name }}</span>
                <div class="program-meta">
                  <span class="handle-text">{{ row.handle }}</span>
                  <el-tag v-if="row.offersBounties" type="success" size="small">有赏金</el-tag>
                  <el-tag v-if="row.isPrivate" type="warning" size="small">私密邀请</el-tag>
                </div>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="资产范围" min-width="240">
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
          <el-table-column label="扫描规则" width="130">
            <template #default="{ row }">
              <span>{{ row.activeRules || 0 }} / {{ row.ruleCount || 0 }}</span>
              <div class="sub-text">{{ presetLabel(row.preset) }}</div>
            </template>
          </el-table-column>
          <el-table-column label="扫描源" min-width="150">
            <template #default="{ row }">
              <span class="sub-text">{{ row.providers }}</span>
            </template>
          </el-table-column>
          <el-table-column label="最近同步" width="160">
            <template #default="{ row }">
              {{ row.lastSyncedAt ? formatDate(row.lastSyncedAt) : "--" }}
            </template>
          </el-table-column>
          <el-table-column label="启用" width="80">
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

      <el-tab-pane label="发现 HackerOne 项目" name="discover">
        <div class="search-term bounty-toolbar">
          <el-form :inline="true" :model="discoverQuery" class="toolbar-form">
            <el-form-item label="数据源">
              <el-radio-group v-model="discoverQuery.source" @change="loadDiscover(1, false)">
                <el-radio-button value="hackerone_public">公开项目库（免 Token）</el-radio-button>
                <el-radio-button value="hackerone_api">我的 HackerOne API（含私密）</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item label="搜索">
              <el-input
                v-model="discoverQuery.query"
                clearable
                placeholder="项目名 / Handle / 域名"
                style="width: 220px"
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

        <el-table v-loading="discoverLoading" :data="discoveredList" border stripe style="width: 100%" empty-text="没有匹配到 HackerOne 项目">
          <el-table-column label="项目" min-width="220">
            <template #default="{ row }">
              <div class="program-name-cell">
                <a :href="row.url" target="_blank" rel="noopener noreferrer" class="program-link">
                  {{ row.name }}
                </a>
                <div class="program-meta">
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
          <el-table-column label="状态" width="110">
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
                @click="openImportH1Dialog(row)"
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

    <!-- Create / Edit Domestic or Custom Program Dialog -->
    <el-dialog
      v-model="programDialogVisible"
      :title="isEditing ? '编辑众测项目' : '导入国内众测 / 自定义项目'"
      width="680px"
    >
      <el-form :model="form" label-width="105px">
        <el-form-item label="所属平台">
          <el-select v-model="form.platform" :disabled="isEditing" style="width: 220px">
            <el-option v-for="item in platformOptions" :key="item.value" :label="item.label" :value="item.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="项目名称" required>
          <el-input v-model="form.name" placeholder="例如：某金融专属众测 / 补天公益-某某厂商" />
        </el-form-item>
        <el-form-item label="项目主页 URL">
          <el-input v-model="form.url" placeholder="可选，项目详情页链接" />
        </el-form-item>
        <el-form-item label="漏洞提交页">
          <el-input v-model="form.submissionUrl" placeholder="可选，挖到泄露后一键跳转的提交地址" />
        </el-form-item>
        <el-form-item label="赏金项目">
          <el-switch v-model="form.offersBounties" />
        </el-form-item>

        <el-form-item label="粘贴资产文本">
          <div class="paste-box">
            <el-input
              v-model="rawScopeText"
              type="textarea"
              :rows="4"
              placeholder="直接粘贴补天/漏洞盒子/SRC 项目范围正文、域名列表、URL 或 HackerOne CSV，点击下方「智能提取资产」自动清洗"
            />
            <div class="paste-actions">
              <el-button size="small" type="primary" plain :loading="extracting" @click="handleExtractTargets">
                智能提取资产
              </el-button>
              <span class="sub-text">支持 *.domain.com、URL、GitHub 组织/仓库及中文公告混排文本</span>
            </div>
          </div>
        </el-form-item>

        <el-form-item label="资产列表" required>
          <div class="targets-editor">
            <div class="target-tags">
              <el-tag
                v-for="(t, idx) in form.targets"
                :key="t"
                closable
                size="small"
                @close="form.targets.splice(idx, 1)"
              >{{ t }}</el-tag>
              <span v-if="form.targets.length === 0" class="sub-text">暂无资产，请粘贴提取或手动添加</span>
            </div>
            <div class="manual-add-row">
              <el-input
                v-model="newTargetInput"
                size="small"
                placeholder="手动补充域名或关键词，回车添加"
                style="width: 260px"
                @keyup.enter="appendManualTarget"
              />
              <el-button size="small" @click="appendManualTarget">添加</el-button>
            </div>
          </div>
        </el-form-item>

        <el-form-item label="扫描源">
          <el-checkbox-group v-model="form.providerList">
            <el-checkbox v-for="p in providerOptions" :key="p.value" :value="p.value">{{ p.label }}</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="规则模板">
          <el-radio-group v-model="form.preset">
            <el-radio value="bounty">实战高危（云密钥 + 敏感凭据 + 数据库 + 正则降噪）</el-radio>
            <el-radio value="cloud">仅云密钥（AKIA / LTAI / AKID）</el-radio>
            <el-radio value="minimal">原样单条</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="programDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitProgramForm">
          {{ isEditing ? "保存并同步规则" : "创建并生成规则" }}
        </el-button>
      </template>
    </el-dialog>

    <!-- Import HackerOne Program Dialog -->
    <el-dialog v-model="h1ImportDialogVisible" title="导入 HackerOne 项目并生成规则" width="560px">
      <div v-if="selectedH1" class="h1-import-summary">
        <p><strong>{{ selectedH1.name }}</strong> <span class="handle-text">({{ selectedH1.handle }})</span></p>
        <p class="sub-text">
          {{ selectedH1.targets && selectedH1.targets.length ? `已识别 ${selectedH1.targets.length} 个有效资产` : "导入时将自动通过 HackerOne API 拉取最新结构化 Scope" }}
        </p>
      </div>
      <el-form :model="h1ImportForm" label-width="90px">
        <el-form-item label="扫描源">
          <el-checkbox-group v-model="h1ImportForm.providerList">
            <el-checkbox v-for="p in providerOptions" :key="p.value" :value="p.value">{{ p.label }}</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="规则模板">
          <el-radio-group v-model="h1ImportForm.preset">
            <el-radio value="bounty">实战高危</el-radio>
            <el-radio value="cloud">仅云密钥</el-radio>
            <el-radio value="minimal">原样单条</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="h1ImportDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="importingH1" @click="confirmImportH1">确认导入并同步规则</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script>
import {
  discoverBountyPrograms,
  extractBountyTargets,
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
        { label: "补天", value: "butian" },
        { label: "漏洞盒子", value: "vulbox" },
        { label: "厂商 SRC", value: "src" },
        { label: "自定义", value: "custom" },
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
      // Monitored programs state
      programsLoading: false,
      programs: [],
      programQuery: { platform: "", query: "" },
      programPage: 1,
      programPageSize: 20,
      programTotal: 0,
      syncingId: null,

      // Discover H1 state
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

      // Create / Edit dialog
      programDialogVisible: false,
      isEditing: false,
      submitting: false,
      extracting: false,
      rawScopeText: "",
      newTargetInput: "",
      form: {
        ID: 0,
        platform: "butian",
        handle: "",
        name: "",
        url: "",
        submissionUrl: "",
        offersBounties: true,
        targets: [],
        providerList: [...DEFAULT_PROVIDERS],
        preset: "bounty",
        status: true,
      },

      // H1 import dialog
      h1ImportDialogVisible: false,
      importingH1: false,
      selectedH1: null,
      h1ImportForm: {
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
        butian: "补天",
        vulbox: "漏洞盒子",
        src: "厂商 SRC",
        custom: "自定义",
      }[p] || p;
    },
    platformTagType(p) {
      return {
        hackerone: "primary",
        butian: "danger",
        vulbox: "warning",
        src: "success",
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
          this.discoverError = res.msg || "拉取 HackerOne 项目失败";
        }
      } catch (e) {
        this.discoverError = "拉取 HackerOne 项目请求失败，请检查服务端网络";
      } finally {
        this.discoverLoading = false;
      }
    },
    openCreateDialog() {
      this.isEditing = false;
      this.rawScopeText = "";
      this.newTargetInput = "";
      this.form = {
        ID: 0,
        platform: "butian",
        handle: "",
        name: "",
        url: "",
        submissionUrl: "",
        offersBounties: true,
        targets: [],
        providerList: [...DEFAULT_PROVIDERS],
        preset: "bounty",
        status: true,
      };
      this.programDialogVisible = true;
    },
    openEditDialog(row) {
      this.isEditing = true;
      this.rawScopeText = "";
      this.newTargetInput = "";
      const providerList = (row.providers || "")
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      this.form = {
        ID: row.ID,
        platform: row.platform,
        handle: row.handle,
        name: row.name,
        url: row.url || "",
        submissionUrl: row.submissionUrl || "",
        offersBounties: Boolean(row.offersBounties),
        targets: [...(row.targets || [])],
        providerList: providerList.length ? providerList : [...DEFAULT_PROVIDERS],
        preset: row.preset || "bounty",
        status: Boolean(row.status),
      };
      this.programDialogVisible = true;
    },
    async handleExtractTargets() {
      if (!this.rawScopeText.trim()) {
        this.$message.warning("请先粘贴资产范围文本");
        return;
      }
      this.extracting = true;
      try {
        const res = await extractBountyTargets({ text: this.rawScopeText });
        if (res.code === 0) {
          const extracted = res.data.targets || [];
          if (!extracted.length) {
            this.$message.warning("未从文本中提取到有效域名或关键词");
            return;
          }
          const merged = Array.from(new Set([...this.form.targets, ...extracted]));
          this.form.targets = merged;
          this.$message.success(`已提取 ${extracted.length} 个资产（共 ${merged.length} 个）`);
        }
      } finally {
        this.extracting = false;
      }
    },
    appendManualTarget() {
      const val = this.newTargetInput.trim();
      if (!val) return;
      if (!this.form.targets.includes(val)) {
        this.form.targets.push(val);
      }
      this.newTargetInput = "";
    },
    async submitProgramForm() {
      if (!this.form.name.trim()) {
        this.$message.warning("请填写项目名称");
        return;
      }
      if (!this.form.targets.length && !this.rawScopeText.trim()) {
        this.$message.warning("请至少添加一个资产目标或粘贴文本提取");
        return;
      }
      if (!this.form.providerList.length) {
        this.$message.warning("请至少选择一个扫描源");
        return;
      }
      this.submitting = true;
      try {
        let res;
        if (this.isEditing) {
          res = await updateBountyProgram({
            ID: this.form.ID,
            name: this.form.name,
            url: this.form.url,
            submissionUrl: this.form.submissionUrl,
            offersBounties: this.form.offersBounties,
            targets: this.form.targets,
            providers: this.form.providerList.join(","),
            preset: this.form.preset,
            status: this.form.status,
            syncNow: true,
          });
        } else {
          res = await createBountyProgram({
            platform: this.form.platform,
            name: this.form.name,
            url: this.form.url,
            submissionUrl: this.form.submissionUrl,
            offersBounties: this.form.offersBounties,
            targets: this.form.targets,
            rawScopeText: this.rawScopeText,
            providers: this.form.providerList.join(","),
            preset: this.form.preset,
            status: true,
            syncNow: true,
          });
        }
        if (res.code === 0) {
          const d = res.data || {};
          this.$message.success(`同步完成：新增 ${d.created || 0} 条规则，更新 ${d.updated || 0} 条，停用 ${d.disabled || 0} 条`);
          this.programDialogVisible = false;
          await this.loadPrograms(1);
        }
      } finally {
        this.submitting = false;
      }
    },
    openImportH1Dialog(row) {
      this.selectedH1 = row;
      this.h1ImportForm = {
        providerList: [...DEFAULT_PROVIDERS],
        preset: "bounty",
      };
      this.h1ImportDialogVisible = true;
    },
    async confirmImportH1() {
      if (!this.selectedH1) return;
      if (!this.h1ImportForm.providerList.length) {
        this.$message.warning("请至少选择一个扫描源");
        return;
      }
      this.importingH1 = true;
      try {
        const res = await createBountyProgram({
          platform: "hackerone",
          handle: this.selectedH1.handle,
          name: this.selectedH1.name,
          url: this.selectedH1.url,
          submissionUrl: this.selectedH1.submissionUrl,
          offersBounties: this.selectedH1.offersBounties,
          isPrivate: this.selectedH1.isPrivate,
          targets: this.selectedH1.targets || [],
          providers: this.h1ImportForm.providerList.join(","),
          preset: this.h1ImportForm.preset,
          status: true,
          syncNow: true,
          fetchRemote: this.discoverQuery.source === "hackerone_api" || !(this.selectedH1.targets && this.selectedH1.targets.length),
        });
        if (res.code === 0) {
          const d = res.data || {};
          this.$message.success(
            `已导入 ${this.selectedH1.name}（${d.totalTargets || 0} 个资产，新增 ${d.created || 0} 条规则）`
          );
          this.h1ImportDialogVisible = false;
          this.selectedH1.imported = true;
          await this.loadPrograms(1);
        }
      } finally {
        this.importingH1 = false;
      }
    },
    async handleSync(row) {
      this.syncingId = row.ID;
      try {
        const res = await syncBountyProgram({
          ID: row.ID,
          fetchRemote: row.platform === "hackerone",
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
        `确定删除众测项目「${row.name}」并同步清理它生成的扫描规则吗？`,
        "删除众测项目",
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
  gap: 10px;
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

.paste-box,
.targets-editor {
  width: 100%;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.paste-actions,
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
