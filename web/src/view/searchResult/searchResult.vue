<template>
  <div>
    <div class="search-term">
      <el-form :inline="true" :model="searchInfo" class="demo-form-inline filter-row">
        <el-form-item label="搜索条件">
          <el-input
            placeholder="仓库名称|匹配内容"
            clearable
            v-model="searchInfo.query"
            style="width: 200px"
          />
        </el-form-item>
        <el-form-item label="关键词">
          <el-input
            placeholder="搜索条件"
            clearable
            v-model="searchInfo.keyword"
            style="width: 140px"
          />
        </el-form-item>
        <el-form-item label="状态">
          <el-select
            v-model="searchInfo.status"
            clearable
            placeholder="全部"
            style="width: 120px"
            @change="onSubmit"
          >
            <el-option
              v-for="item in statusOptions"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-checkbox v-model="searchInfo.verifiedOnly" @change="onSubmit">仅看已验活</el-checkbox>
        </el-form-item>
        <el-form-item class="filter-actions">
          <div class="filter-actions__btns">
            <el-button type="primary" @click="onSubmit">查询</el-button>
            <el-button @click="exportResult">导出</el-button>
          </div>
        </el-form-item>
      </el-form>

      <div class="action-row">
        <el-button
          type="success"
          :disabled="!hasSelection"
          @click="confirmBulk(false)"
        >
          批量确认
        </el-button>
        <el-button
          type="danger"
          :disabled="!hasSelection"
          @click="confirmBulk(true)"
        >
          批量忽略
        </el-button>
      </div>
    </div>

    <el-table
      :data="tableData"
      @selection-change="handleSelectionChange"
      border
      ref="multipleTable"
      stripe
      style="width: 100%"
      tooltip-effect="dark"
      empty-text="暂无匹配结果"
    >
      <el-table-column type="selection" width="55" />
      <el-table-column label="ID" prop="ID" width="50" />
      <el-table-column label="文件" width="180">
        <template #default="scope">
          <a
            v-if="safeHttpUrl(scope.row.url)"
            :href="safeHttpUrl(scope.row.url)"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ scope.row.repo + "/" + scope.row.path }}
          </a>
          <span v-else>{{ scope.row.repo + "/" + scope.row.path }}</span>
        </template>
      </el-table-column>
      <el-table-column label="匹配内容" prop="matches" min-width="320">
        <template #default="scope">
          <pre
            v-if="scope.row.text_matches"
            class="search-result-matches"
            v-html="renderTextMatches(scope.row.text_matches, scope.row.keyword)"
          ></pre>
          <pre
            v-else-if="scope.row.matches"
            class="search-result-matches"
            v-html="renderMatches(scope.row.matches, scope.row.keyword)"
          ></pre>
        </template>
      </el-table-column>
      <el-table-column label="验活" width="150">
        <template #default="scope">
          <div v-if="scope.row.validationStatus === 'valid'" class="program-badge-cell">
            <el-tag size="small" type="success" effect="dark">已验活</el-tag>
            <span v-if="scope.row.validationDetail" class="verified-detail" :title="scope.row.validationDetail">
              {{ scope.row.validationDetail }}
            </span>
          </div>
          <span v-else class="muted-text">--</span>
        </template>
      </el-table-column>
      <el-table-column label="众测 / 报告" width="150">
        <template #default="scope">
          <div class="program-badge-cell">
            <el-link
              v-if="safeHttpUrl(scope.row.reportUrl)"
              :href="safeHttpUrl(scope.row.reportUrl)"
              type="success"
              target="_blank"
              rel="noopener noreferrer"
            >
              已提交报告
            </el-link>
            <span v-else-if="scope.row.reportUrl" class="verified-detail">已提交报告</span>
            <template v-else-if="scope.row.programUrl || scope.row.programHandle">
              <el-tag v-if="scope.row.bountyPlatform" size="small" effect="plain">
                {{ scope.row.bountyPlatform }}
              </el-tag>
              <el-link
                v-if="safeHttpUrl(scope.row.programUrl)"
                :href="safeHttpUrl(scope.row.programUrl)"
                type="primary"
                target="_blank"
                rel="noopener noreferrer"
                class="verified-detail"
              >
                {{ scope.row.programHandle || "提交页" }}
              </el-link>
              <span v-else class="verified-detail">{{ scope.row.programHandle || scope.row.programUrl }}</span>
            </template>
            <span v-else class="muted-text">--</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="关键词" prop="keyword" width="100" show-overflow-tooltip />
      <el-table-column label="日期" width="100">
        <template #default="scope">{{ formatDate(scope.row.CreatedAt) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="scope">
          <el-tag size="small" :type="statusTagType(scope.row.status)" effect="dark">
            {{ statusFilter(scope.row.status) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="255">
        <template #default="scope">
          <el-button
            v-if="scope.row.status === 1"
            size="small"
            type="success"
            plain
            @click="openReportDialog(scope.row)"
          >
            提交报告
          </el-button>
          <el-button
            v-else
            size="small"
            type="primary"
            @click="confirmResult(scope.row)"
          >
            确认
          </el-button>
          <el-button
            size="small"
            type="danger"
            :disabled="scope.row.status === 2"
            @click="updateSearchResult(scope.row, 2)"
          >
            忽略
          </el-button>
          <el-button
            size="small"
            type="warning"
            plain
            @click="confirmIgnoreRepo(scope.row)"
          >
            忽略整仓
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-pagination
      :current-page="page"
      :page-size="pageSize"
      :page-sizes="[10, 30, 50, 100]"
      :total="total"
      @current-change="handleCurrentChange"
      @size-change="handleSizeChange"
      layout="total, sizes, prev, pager, next, jumper"
    />

    <el-dialog
      v-model="reportDialogVisible"
      title="快速提交众测报告"
      width="740px"
      :close-on-click-modal="false"
      @close="onReportDialogClose"
    >
      <el-alert
        v-if="reportTarget && reportTarget.reportUrl"
        type="warning"
        show-icon
        :closable="false"
        style="margin-bottom: 12px"
      >
        <template #title>
          该结果已提交过报告：
          <el-link
            v-if="safeHttpUrl(reportTarget.reportUrl)"
            :href="safeHttpUrl(reportTarget.reportUrl)"
            type="warning"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ reportTarget.reportUrl }}
          </el-link>
          <span v-else>{{ reportTarget.reportUrl }}</span>
          ，重复提交前请确认。
        </template>
      </el-alert>
      <el-alert
        v-if="reportForm.aiNote"
        :title="reportForm.aiNote"
        type="info"
        show-icon
        :closable="false"
        style="margin-bottom: 12px"
      />
      <el-form :model="reportForm" label-width="110px">
        <el-form-item label="命中文件">
          <el-link
            v-if="reportTarget && safeHttpUrl(reportTarget.url)"
            :href="safeHttpUrl(reportTarget.url)"
            type="primary"
            target="_blank"
            rel="noopener noreferrer"
          >
            {{ reportTarget.repo }}/{{ reportTarget.path }}
          </el-link>
          <span v-else-if="reportTarget">
            {{ reportTarget.repo }}/{{ reportTarget.path }}
          </span>
        </el-form-item>
        <el-form-item label="验证证据">
          <div class="report-evidence-row">
            <el-input
              v-model="reportEvidence"
              placeholder="可选：补充验证结果（如 HTTP 200、lptag、返回账号信息等）后重新生成草稿"
            />
            <el-button :loading="reportDrafting" @click="generateReportDraft(false)">
              AI 生成草稿
            </el-button>
          </div>
        </el-form-item>
        <el-form-item label="众测平台 / Handle">
          <div class="report-inline-row">
            <el-input
              v-model="reportForm.teamHandle"
              placeholder="HackerOne Handle（如 coupang）"
              style="width: 220px"
              @input="onTeamHandleChange"
            />
            <el-input
              v-model="reportForm.programUrl"
              placeholder="众测提交页链接（通用平台跳转用）"
              style="flex: 1"
            />
          </div>
        </el-form-item>
        <el-form-item v-if="isHackerOnePlatform" label="H1 资产 Scope">
          <div class="report-scope-col">
            <div class="report-inline-row">
              <el-select
                v-model="reportForm.structuredScopeId"
                clearable
                filterable
                placeholder="可选：从 HackerOne 拉取 In-Scope 资产"
                style="flex: 1"
              >
                <el-option
                  v-for="scopeItem in h1Scopes"
                  :key="scopeItem.id"
                  :label="`${scopeItem.assetIdentifier} (${scopeItem.assetType}${scopeItem.eligibleForBounty ? ' · 赏金' : ''})`"
                  :value="scopeItem.id"
                />
              </el-select>
              <el-button :loading="h1ScopesLoading" @click="loadH1Scopes(false)">
                拉取 Scope
              </el-button>
            </div>
            <div v-if="hackerOneConfigured === false" class="h1-scope-tip">
              未配置 HackerOne API 凭证，可先复制草稿手动提交，或在服务端配置后再拉取 Scope / 直交。
            </div>
          </div>
        </el-form-item>
        <el-form-item label="严重程度 / CWE">
          <div class="report-inline-row">
            <el-select v-model="reportForm.severityRating" style="width: 160px">
              <el-option label="Critical" value="critical" />
              <el-option label="High" value="high" />
              <el-option label="Medium" value="medium" />
              <el-option label="Low" value="low" />
              <el-option label="None" value="none" />
            </el-select>
            <el-input
              v-model="reportForm.suggestedWeakness"
              placeholder="建议 Weakness / CWE"
              readonly
              style="flex: 1"
            />
          </div>
        </el-form-item>
        <el-form-item label="报告标题" required>
          <el-input v-model="reportForm.title" placeholder="Report title" />
        </el-form-item>
        <el-form-item label="报告正文" required>
          <el-input
            v-model="reportForm.body"
            type="textarea"
            :rows="10"
            placeholder="Markdown 报告正文"
          />
        </el-form-item>
        <el-form-item label="安全影响" required>
          <el-input
            v-model="reportForm.impact"
            type="textarea"
            :rows="3"
            placeholder="Impact"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="report-dialog-footer">
          <el-button @click="reportDialogVisible = false">取消</el-button>
          <el-button
            :type="isHackerOnePlatform ? 'default' : 'primary'"
            @click="copyAndOpenProgram"
          >
            复制草稿并打开提交页
          </el-button>
          <el-button
            v-if="isHackerOnePlatform"
            type="primary"
            :loading="reportSubmitting"
            :disabled="reportDrafting || !(reportForm.teamHandle || '').trim() || !(reportForm.impact || '').trim()"
            @click="submitToHackerOne"
          >
            直交到 HackerOne
          </el-button>
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script>
import {
  getSearchResultList,
  updateSearchResultStatusByIds,
  ignoreRepo,
  exportSearchResult,
  draftSearchResultReport,
  getBountyProgramScopes,
  submitBountyReport,
} from "@/api/searchResult";
import { formatDate } from "@/utils/date";
import infoList from "@/mixins/infoList";

export default {
  name: "SearchResult",
  mixins: [infoList],
  data() {
    return {
      listApi: getSearchResultList,
      dialogFormVisible: false,
      type: "",
      // Default to status 0 ("未处理") so triage opens on unprocessed findings.
      // Clearing the select sets status to null, which normalizeSearchInfo maps to -1
      // ("全部", backend skips status filter when Status < 0).
      searchInfo: {
        status: 0,
        verifiedOnly: false,
      },
      statusOptions: [
        { label: "未处理", value: 0 },
        { label: "已确认", value: 1 },
        { label: "已忽略", value: 2 },
      ],
      multipleSelection: [],
      formData: {
        repo: "",
        matches: "",
        keyword: "",
        path: "",
        url: "",
        status: 0,
      },
      reportDialogVisible: false,
      reportTarget: null,
      reportEvidence: "",
      reportDrafting: false,
      reportSubmitting: false,
      h1ScopesLoading: false,
      h1Scopes: [],
      hackerOneConfigured: null,
      draftRequestSeq: 0,
      scopeRequestSeq: 0,
      reportForm: {
        resultId: 0,
        bountyPlatform: "",
        teamHandle: "",
        programUrl: "",
        structuredScopeId: null,
        severityRating: "high",
        suggestedWeakness: "",
        title: "",
        body: "",
        impact: "",
        aiNote: "",
      },
    };
  },
  computed: {
    hasSelection() {
      return this.multipleSelection.length > 0;
    },
    isHackerOnePlatform() {
      return !this.reportForm.bountyPlatform || this.reportForm.bountyPlatform === "hackerone";
    },
  },
  methods: {
    formatDate,
    safeHttpUrl(rawUrl) {
      const value = String(rawUrl || "").trim();
      if (!value) return "";
      try {
        const parsed = new URL(value);
        if (parsed.protocol === "http:" || parsed.protocol === "https:") {
          return parsed.href;
        }
      } catch (e) {
        return "";
      }
      return "";
    },
    // Backend treats Status < 0 as "no status filter". Null/empty from clearable
    // would otherwise omit the param and bind to Go's zero value (0 = 未处理).
    normalizeSearchInfo() {
      const info = { ...this.searchInfo };
      if (info.status === null || info.status === undefined || info.status === "") {
        info.status = -1;
      }
      if (!info.verifiedOnly) {
        delete info.verifiedOnly;
      }
      return info;
    },
    async getTableData(page = this.page, pageSize = this.pageSize) {
      const table = await this.listApi({
        page,
        pageSize,
        ...this.normalizeSearchInfo(),
      });
      if (table.code === 0) {
        this.tableData = table.data.list;
        this.total = table.data.total;
        this.page = table.data.page;
        this.pageSize = table.data.pageSize;
      }
    },
    statusFilter(val) {
      return { 0: "未处理", 1: "已确认", 2: "已忽略" }[val] ?? "未知";
    },
    statusTagType(val) {
      if (val === 1) return "success";
      if (val === 2) return "info";
      return "warning";
    },
    escapeHtml(value) {
      const entities = {
        "&": "&amp;",
        "<": "&lt;",
        ">": "&gt;",
        '"': "&quot;",
        "'": "&#39;",
      };
      return String(value ?? "").replace(/[&<>"']/g, (character) => entities[character]);
    },
    escapeRegExp(value) {
      return String(value ?? "").replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    },
    highlightKeyword(value, keyword) {
      const text = String(value ?? "");
      if (!keyword) return this.escapeHtml(text);
      const pattern = new RegExp(this.escapeRegExp(keyword), "gi");
      let cursor = 0;
      let rendered = "";
      text.replace(pattern, (match, offset) => {
        rendered += this.escapeHtml(text.slice(cursor, offset));
        rendered += `<mark class="search-result-highlight">${this.escapeHtml(match)}</mark>`;
        cursor = offset + match.length;
        return match;
      });
      return rendered + this.escapeHtml(text.slice(cursor));
    },
    renderTextMatches(value, keyword) {
      if (!value) return "";
      if (typeof value === "string") return this.highlightKeyword(value, keyword);
      if (!Array.isArray(value)) return this.highlightKeyword(value, keyword);

      return value
        .map((item) => {
          const fragment = String(item?.fragment ?? "");
          const ranges = (item?.matches || [])
            .filter((match) => Array.isArray(match?.indices) && match.indices.length >= 2)
            .map((match) => [Number(match.indices[0]), Number(match.indices[1])])
            .filter(([start, end]) => Number.isFinite(start) && Number.isFinite(end))
            .sort((a, b) => a[0] - b[0]);

          if (!ranges.length) return this.escapeHtml(fragment);

          let cursor = 0;
          let rendered = "";
          ranges.forEach(([start, end]) => {
            const safeStart = Math.max(0, start);
            const safeEnd = Math.min(fragment.length, end);
            if (safeEnd <= safeStart || safeStart < cursor) return;
            rendered += this.escapeHtml(fragment.slice(cursor, safeStart));
            rendered += `<mark class="search-result-highlight">${this.escapeHtml(
              fragment.slice(safeStart, safeEnd)
            )}</mark>`;
            cursor = safeEnd;
          });
          rendered += this.escapeHtml(fragment.slice(cursor));
          return rendered;
        })
        .join("\n=====================================\n");
    },
    renderMatches(value, keyword) {
      return this.highlightKeyword(value, keyword);
    },
    onSubmit() {
      this.page = 1;
      this.pageSize = 100;
      this.getTableData();
    },
    async exportResult() {
      try {
        await exportSearchResult(this.normalizeSearchInfo());
      } catch (e) {
        this.$message({ type: "error", message: "导出失败" });
      }
    },
    handleSelectionChange(val) {
      this.multipleSelection = val;
    },
    confirmBulk(isIgnore) {
      if (!this.hasSelection) {
        this.$message({ type: "warning", message: "请选择要操作的数据" });
        return;
      }
      const action = isIgnore ? "忽略" : "确认";
      this.$confirm(
        `确定批量${action}选中的 ${this.multipleSelection.length} 条结果吗？`,
        `批量${action}`,
        {
          confirmButtonText: "确定",
          cancelButtonText: "取消",
          type: isIgnore ? "warning" : "info",
        }
      )
        .then(() => this.onChange(isIgnore))
        .catch(() => {});
    },
    async onChange(isIgnore) {
      const ids = this.multipleSelection.map((item) => item.ID);
      const res = await updateSearchResultStatusByIds({
        ids,
        status: isIgnore ? 2 : 1,
      });
      if (res.code === 0) {
        this.$message({ type: "success", message: "操作成功" });
        if (this.tableData.length == ids.length && this.page > 1) {
          this.page--;
        }
        await this.getTableData();
      }
    },
    async updateSearchResult(row, status) {
      const updateRes = await updateSearchResultStatusByIds({
        ids: [row.ID],
        status,
      });
      if (updateRes.code === 0) {
        this.$message({
          type: "success",
          message: status === 1 ? "已确认" : "已忽略",
        });
        await this.getTableData();
        return true;
      }
      return false;
    },
    confirmResult(row) {
      const snapshot = { ...row, status: 1 };
      this.$confirm("是否同时起草并提交众测报告？", "确认结果", {
        distinguishCancelAndClose: true,
        confirmButtonText: "确认并提交报告",
        cancelButtonText: "仅确认",
        type: "info",
      })
        .then(async () => {
          const ok = await this.updateSearchResult(row, 1);
          if (ok) {
            await this.openReportDialog(snapshot);
          }
        })
        .catch(async (action) => {
          if (action === "cancel") {
            await this.updateSearchResult(row, 1);
          }
        });
    },
    confirmIgnoreRepo(row) {
      if (!row.repo) return;
      this.$confirm(
        `确定忽略整个仓库「${row.repo}」吗？该仓库的历史和后续扫描结果都将被自动跳过。`,
        "忽略整仓",
        {
          confirmButtonText: "忽略整仓",
          cancelButtonText: "取消",
          type: "warning",
        }
      )
        .then(async () => {
          const res = await ignoreRepo({ repo: row.repo });
          if (res.code === 0) {
            this.$message.success(`已忽略整仓：${row.repo}`);
            await this.getTableData();
          }
        })
        .catch(() => {});
    },
    onReportDialogClose() {
      this.draftRequestSeq += 1;
      this.scopeRequestSeq += 1;
      this.reportDrafting = false;
      this.h1ScopesLoading = false;
    },
    onTeamHandleChange() {
      this.scopeRequestSeq += 1;
      this.h1ScopesLoading = false;
      this.h1Scopes = [];
      this.reportForm.structuredScopeId = null;
    },
    async openReportDialog(row) {
      this.draftRequestSeq += 1;
      this.scopeRequestSeq += 1;
      this.reportDrafting = false;
      this.h1ScopesLoading = false;
      this.reportTarget = row;
      this.reportEvidence = "";
      this.h1Scopes = [];
      this.hackerOneConfigured = null;
      this.reportForm = {
        resultId: row.ID,
        bountyPlatform: row.bountyPlatform || "",
        teamHandle: row.programHandle || "",
        programUrl: row.programUrl || "",
        structuredScopeId: null,
        severityRating: row.validationStatus === "valid" ? "high" : "medium",
        suggestedWeakness: "CWE-798: Use of Hard-coded Credentials",
        title: "",
        body: "",
        impact: "",
        aiNote: "",
      };
      this.reportDialogVisible = true;
      const targetResultId = row.ID;
      const draftOk = await this.generateReportDraft(true);
      if (
        !draftOk ||
        !this.reportDialogVisible ||
        this.reportForm.resultId !== targetResultId
      ) {
        return;
      }
      if (
        this.hackerOneConfigured &&
        this.reportForm.bountyPlatform === "hackerone" &&
        (this.reportForm.teamHandle || "").trim()
      ) {
        this.loadH1Scopes(true);
      }
    },
    async generateReportDraft(isInitial = false) {
      if (!this.reportTarget) return false;
      const targetId = this.reportTarget.ID;
      const seq = ++this.draftRequestSeq;
      this.reportDrafting = true;
      try {
        const res = await draftSearchResultReport({
          resultId: targetId,
          evidence: this.reportEvidence,
        });
        if (
          seq !== this.draftRequestSeq ||
          !this.reportDialogVisible ||
          this.reportForm.resultId !== targetId
        ) {
          return false;
        }
        if (res && res.code === 0 && res.data) {
          const d = res.data;
          this.hackerOneConfigured = Boolean(d.hackerOneConfigured);
          if (isInitial) {
            this.reportForm.bountyPlatform = d.bountyPlatform || this.reportForm.bountyPlatform;
            this.reportForm.teamHandle = d.programHandle || this.reportForm.teamHandle;
            this.reportForm.programUrl = d.programUrl || this.reportForm.programUrl;
            this.reportForm.severityRating = d.severityRating || this.reportForm.severityRating || "medium";
          } else {
            if (!this.reportForm.bountyPlatform && d.bountyPlatform) {
              this.reportForm.bountyPlatform = d.bountyPlatform;
            }
            if (!(this.reportForm.teamHandle || "").trim() && d.programHandle) {
              this.reportForm.teamHandle = d.programHandle;
            }
            if (!(this.reportForm.programUrl || "").trim() && d.programUrl) {
              this.reportForm.programUrl = d.programUrl;
            }
            if (!this.reportForm.severityRating && d.severityRating) {
              this.reportForm.severityRating = d.severityRating;
            }
          }
          this.reportForm.title = d.title || "";
          this.reportForm.body = d.body || "";
          this.reportForm.impact = d.impact || "";
          this.reportForm.suggestedWeakness = d.suggestedWeakness || "";
          this.reportForm.aiNote = d.aiNote || (d.aiGenerated ? "已由 AI 生成报告草稿，提交前请复核。" : "");
          return true;
        }
        return false;
      } finally {
        if (seq === this.draftRequestSeq) {
          this.reportDrafting = false;
        }
      }
    },
    async loadH1Scopes(silent = false) {
      const handle = (this.reportForm.teamHandle || "").trim();
      if (!handle) {
        if (!silent) this.$message.warning("请先填写 HackerOne Handle");
        return;
      }
      const targetId = this.reportForm.resultId;
      const seq = ++this.scopeRequestSeq;
      this.h1ScopesLoading = true;
      try {
        const res = await getBountyProgramScopes(
          { platform: this.reportForm.bountyPlatform || "hackerone", handle },
          { hideErrorMessage: true, donNotShowLoading: silent }
        );
        if (
          seq !== this.scopeRequestSeq ||
          !this.reportDialogVisible ||
          this.reportForm.resultId !== targetId ||
          (this.reportForm.teamHandle || "").trim() !== handle
        ) {
          return;
        }
        if (res && res.code === 0) {
          this.h1Scopes = res.data?.scopes || [];
          if (!silent && this.h1Scopes.length === 0) {
            this.$message.info("未获取到可提交的 Scope 资产");
          }
        } else if (!silent) {
          const msg =
            res?.msg ||
            res?.response?.data?.msg ||
            res?.message ||
            "拉取 HackerOne Scope 失败";
          this.$message.error(msg);
        }
      } catch (e) {
        if (seq === this.scopeRequestSeq && !silent) {
          this.$message.error(e?.message || "拉取 HackerOne Scope 失败");
        }
      } finally {
        if (seq === this.scopeRequestSeq) {
          this.h1ScopesLoading = false;
        }
      }
    },
    async copyAndOpenProgram() {
      const markdown = [
        `# ${this.reportForm.title}`,
        "",
        this.reportForm.body,
        "",
        "### Impact",
        this.reportForm.impact,
      ].join("\n");
      try {
        await navigator.clipboard.writeText(markdown);
        this.$message.success("报告草稿已复制到剪贴板");
      } catch (e) {
        this.$message.warning("剪贴板复制失败，请手动复制正文");
      }
      const handle = (this.reportForm.teamHandle || "").trim();
      const rawTargetUrl =
        (this.reportForm.programUrl || "").trim() ||
        (handle ? `https://hackerone.com/${encodeURIComponent(handle)}/reports/new` : "");
      const targetUrl = this.safeHttpUrl(rawTargetUrl);
      if (targetUrl) {
        window.open(targetUrl, "_blank", "noopener,noreferrer");
      } else if (rawTargetUrl) {
        this.$message.warning("提交页链接协议不合法，仅支持 http/https");
      }
    },
    async submitToHackerOne() {
      const teamHandle = (this.reportForm.teamHandle || "").trim();
      const title = (this.reportForm.title || "").trim();
      const body = (this.reportForm.body || "").trim();
      const impact = (this.reportForm.impact || "").trim();
      if (!teamHandle || !title || !body || !impact) {
        this.$message.warning("请填写 HackerOne Handle、报告标题、正文和安全影响");
        return;
      }
      this.reportSubmitting = true;
      try {
        const payload = {
          resultId: this.reportForm.resultId,
          platform: this.reportForm.bountyPlatform || "hackerone",
          programHandle: teamHandle,
          title,
          body,
          impact,
          severityRating: this.reportForm.severityRating || "medium",
        };
        if (this.reportForm.structuredScopeId) {
          payload.scopeId = Number(this.reportForm.structuredScopeId);
        }
        const res = await submitBountyReport(payload);
        if (res && res.code === 0) {
          const url = res.data?.reportUrl;
          this.$message.success(url ? `提交成功：${url}` : "报告已提交到 HackerOne");
          this.reportDialogVisible = false;
          await this.getTableData();
        }
      } finally {
        this.reportSubmitting = false;
      }
    },
  },
  async created() {
    await this.getTableData();
  },
};
</script>

<style scoped>
.filter-row {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  column-gap: 12px;
  row-gap: 8px;
  margin-bottom: 0;
}

.filter-row :deep(.el-form-item) {
  display: inline-flex;
  align-items: center;
  margin-right: 0;
  margin-bottom: 0;
}

.filter-row :deep(.el-form-item__label),
.filter-row :deep(.el-form-item__content) {
  line-height: 32px;
  height: auto;
}

/* no-label actions sit on the same baseline as inputs */
.filter-actions :deep(.el-form-item__content) {
  display: flex;
  align-items: center;
  min-height: 32px;
}

.filter-actions__btns {
  display: inline-flex;
  align-items: center;
  gap: 10px;
}

.filter-actions__btns :deep(.el-button + .el-button) {
  margin-left: 0;
}

.action-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  padding-top: 10px;
  border-top: 1px solid rgba(148, 163, 184, 0.12);
  margin-top: 10px;
}

.action-row :deep(.el-button + .el-button) {
  margin-left: 0;
}

.program-badge-cell {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 4px;
}

.muted-text {
  opacity: 0.5;
}

.verified-detail {
  font-size: 11px;
  opacity: 0.78;
  max-width: 150px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.report-evidence-row,
.report-inline-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.report-scope-col {
  display: flex;
  flex-direction: column;
  gap: 4px;
  width: 100%;
}

.h1-scope-tip {
  font-size: 12px;
  line-height: 1.4;
  color: var(--el-text-color-secondary, #909399);
}

.report-dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>

<style>
.el-table pre {
  white-space: pre-line;
}

.search-result-matches {
  margin: 0;
  overflow-wrap: anywhere;
}

.search-result-highlight {
  display: inline;
  padding: 0 0.18em;
  border-radius: 0.2em;
  color: #1f2937;
  background: #f6c945;
  box-shadow: 0 0 0 1px rgba(255, 220, 90, 0.35);
  font-weight: 700;
}
</style>
