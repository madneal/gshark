<template>
  <div>
    <div class="search-term">
      <el-form :inline="true" :model="searchInfo" class="demo-form-inline">
        <el-form-item label="规则类型">
          <el-input placeholder="搜索条件" clearable v-model="searchInfo.type" />
        </el-form-item>
        <el-form-item label="规则内容">
          <el-input placeholder="搜索条件" clearable v-model="searchInfo.content" />
        </el-form-item>
        <el-form-item label="规则名称">
          <el-input placeholder="搜索条件" clearable v-model="searchInfo.name" />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="onSubmit">查询</el-button>
          <el-button type="primary" @click="openDialog">新增规则</el-button>
          <el-button
            type="danger"
            :disabled="multipleSelection.length === 0"
            @click="confirmDelete"
          >
            批量删除
          </el-button>
        </el-form-item>
        <el-form-item>
          <el-upload
            action="/api/rule/uploadRules"
            ref="ruleData"
            :with-credentials="true"
            :headers="{ 'x-token': $store.getters['user/token'] }"
            :show-file-list="false"
            :on-success="uploadSuccess"
          >
            <template #trigger>
              <el-button>CSV 导入</el-button>
            </template>
          </el-upload>
        </el-form-item>
        <el-form-item>
          <el-button @click="openH1Dialog">众测项目导入</el-button>
        </el-form-item>
        <el-form-item>
          <el-button
            tag="a"
            link
            type="primary"
            href="https://github.com/madneal/gshark/blob/master/template.csv"
            target="_blank"
            rel="noopener noreferrer"
          >
            规则导入模板
          </el-button>
        </el-form-item>
      </el-form>
    </div>

    <el-table
      class="rule-table"
      :data="tableData"
      @selection-change="handleSelectionChange"
      border
      ref="multipleTable"
      stripe
      style="width: 100%"
      tooltip-effect="dark"
    >
      <el-table-column type="selection" width="55" />
      <el-table-column label="日期" width="180">
        <template #default="scope">{{ formatDate(scope.row.CreatedAt) }}</template>
      </el-table-column>
      <el-table-column label="规则类型" prop="ruleType" width="120" />
      <el-table-column label="规则内容" prop="content" min-width="200" show-overflow-tooltip />
      <el-table-column label="本地匹配正则" prop="matchPattern" min-width="180" show-overflow-tooltip />
      <el-table-column label="规则名称" prop="name" min-width="160" show-overflow-tooltip />
      <el-table-column label="众测项目" min-width="170" show-overflow-tooltip>
        <template #default="scope">
          <div v-if="scope.row.programUrl || scope.row.programHandle" class="bounty-cell">
            <el-tag v-if="scope.row.bountyPlatform" size="small" effect="plain">
              {{ scope.row.bountyPlatform }}
            </el-tag>
            <el-link
              v-if="safeHttpUrl(scope.row.programUrl)"
              :href="safeHttpUrl(scope.row.programUrl)"
              type="primary"
              target="_blank"
              rel="noopener noreferrer"
            >
              {{ scope.row.programHandle || scope.row.programUrl }}
            </el-link>
            <span v-else>{{ scope.row.programHandle || scope.row.programUrl }}</span>
          </div>
          <span v-else class="bounty-empty">--</span>
        </template>
      </el-table-column>
      <el-table-column label="规则描述" prop="desc" min-width="260" show-overflow-tooltip />
      <el-table-column label="状态" width="132" fixed="right">
        <template #default="scope">
          <div class="rule-status">
            <el-switch
              v-model="scope.row.status"
              :active-value="true"
              :inactive-value="false"
              :aria-label="`${scope.row.name || '规则'}：${scope.row.status ? '已启用' : '已停用'}`"
              @change="switchStatus(scope.row.ID, scope.row.status)"
            />
            <span class="rule-status__text" aria-hidden="true">{{ scope.row.status ? '已启用' : '已停用' }}</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="156" fixed="right">
        <template #default="scope">
          <el-button size="small" type="primary" @click="updateRule(scope.row)">
            变更
          </el-button>
          <el-button size="small" type="danger" @click="deleteRow(scope.row)">
            删除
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

    <el-dialog :before-close="closeDialog" v-model="dialogFormVisible" title="新增规则">
      <el-form :model="formData" label-position="right" label-width="100px">
        <el-form-item label="规则类型:" required>
          <el-checkbox-group v-model="formData.ruleType">
            <el-checkbox v-for="ruleType in types" :label="ruleType" :key="ruleType">
              {{ typeLabels[ruleType] || ruleType }}
            </el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="规则内容:" required>
          <el-input
            v-model="formData.content"
            clearable
            placeholder="例如：ghp_；README 仓库搜索可填写 ghp_ in:readme"
          />
        </el-form-item>
        <el-form-item label="本地匹配正则:">
          <el-input
            v-model="formData.matchPattern"
            type="textarea"
            :rows="3"
            clearable
            placeholder="可选，对返回的代码或 README 内容进行本地校验"
          />
        </el-form-item>
        <el-form-item label="规则名称:">
          <el-input v-model="formData.name" clearable placeholder="请输入" />
        </el-form-item>
        <el-form-item label="规则描述:">
          <el-input v-model="formData.desc" clearable placeholder="请输入" />
        </el-form-item>
        <el-form-item label="众测平台:">
          <el-select
            v-model="formData.bountyPlatform"
            clearable
            placeholder="可选，绑定众测平台"
            style="width: 100%"
            @change="onBountyMetaChange"
          >
            <el-option label="HackerOne" value="hackerone" />
            <el-option label="Bugcrowd" value="bugcrowd" />
            <el-option label="Intigriti" value="intigriti" />
            <el-option label="YesWeHack" value="yeswehack" />
            <el-option label="SRC / 企业应急响应" value="src" />
            <el-option label="自定义" value="custom" />
          </el-select>
        </el-form-item>
        <el-form-item label="项目 Handle:">
          <el-input
            v-model="formData.programHandle"
            clearable
            placeholder="如 coupang、shopify（HackerOne 直交必填）"
            @blur="onBountyMetaChange"
            @clear="onBountyMetaChange"
          />
        </el-form-item>
        <el-form-item label="众测提交链接:">
          <el-input
            v-model="formData.programUrl"
            clearable
            placeholder="如 https://hackerone.com/coupang/reports/new"
          />
        </el-form-item>
        <el-form-item label="状态:">
          <el-switch v-model="formData.status" aria-label="规则状态" active-text="已启用" inactive-text="已停用" />
        </el-form-item>
      </el-form>
      <template #footer>
        <div class="dialog-footer">
          <el-button @click="closeDialog">取 消</el-button>
          <el-button @click="enterDialog" type="primary">确 定</el-button>
        </div>
      </template>
    </el-dialog>

    <el-dialog v-model="h1DialogVisible" title="众测项目导入" width="600px">
      <el-form label-width="95px">
        <el-form-item label="众测平台">
          <el-radio-group v-model="h1Form.platform" @change="onImportPlatformChange">
            <el-radio v-for="p in importPlatforms" :key="p.value" :value="p.value">
              {{ p.label }}
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="搜索项目">
          <div class="h1-search-row">
            <el-input
              v-model="h1Query"
              clearable
              placeholder="输入项目名、handle 或域名，如 shopify、openai"
              @keyup.enter="searchH1"
            />
            <el-checkbox v-model="h1BountyOnly" @change="searchH1">仅赏金</el-checkbox>
            <el-button type="primary" :loading="h1Searching" @click="searchH1">搜索</el-button>
          </div>
        </el-form-item>
        <el-form-item v-if="h1Results.length" label="选择项目">
          <div class="h1-results-list">
            <div
              v-for="item in h1Results"
              :key="item.handle"
              class="h1-result-item"
              :class="{ active: h1Form.handle === item.handle }"
              @click="h1Form.handle = item.handle"
            >
              <span><strong>{{ item.name }}</strong> ({{ item.handle }})</span>
              <span class="h1-meta">{{ (item.targets || []).length }} 个资产</span>
            </div>
          </div>
        </el-form-item>
        <el-form-item label="Handle" required>
          <el-input
            v-model="h1Form.handle"
            placeholder="可直接输入目标项目的 handle / slug"
          />
        </el-form-item>
        <el-form-item label="扫描源">
          <el-checkbox-group v-model="h1Form.providers">
            <el-checkbox value="github">github</el-checkbox>
            <el-checkbox value="postman">postman</el-checkbox>
            <el-checkbox value="sourcegraph">sourcegraph</el-checkbox>
            <el-checkbox value="gitlab">gitlab</el-checkbox>
            <el-checkbox value="github_issue">github_issue</el-checkbox>
            <el-checkbox value="gist">gist</el-checkbox>
            <el-checkbox value="domain">domain</el-checkbox>
            <el-checkbox value="npm">npm</el-checkbox>
            <el-checkbox value="pypi">pypi</el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item label="规则模板">
          <el-radio-group v-model="h1Form.preset">
            <el-radio value="bounty">实战高危</el-radio>
            <el-radio value="cloud">仅云密钥</el-radio>
            <el-radio value="minimal">原样单条</el-radio>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="h1DialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="h1Importing" @click="submitH1Import">导入规则</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script>
import {
  createRule,
  deleteRule,
  deleteRuleByIds,
  updateRule,
  findRule,
  getRuleList,
  switchRule,
  searchHackerOne,
  importHackerOne,
} from "@/api/rule";
import { formatDate } from "@/utils/date";
import infoList from "@/mixins/infoList";

export default {
  name: "Rule",
  mixins: [infoList],
  data() {
    return {
      listApi: getRuleList,
      dialogFormVisible: false,
      h1DialogVisible: false,
      h1Query: "",
      h1BountyOnly: true,
      h1Searching: false,
      h1Importing: false,
      h1Results: [],
      importPlatforms: [
        { label: "HackerOne", value: "hackerone", url: (h) => `https://hackerone.com/${h}/reports/new` },
        { label: "Bugcrowd", value: "bugcrowd", url: (h) => `https://bugcrowd.com/engagements/${h}` },
        { label: "Intigriti", value: "intigriti", url: (h) => `https://app.intigriti.com/programs/${h}` },
        { label: "YesWeHack", value: "yeswehack", url: (h) => `https://yeswehack.com/programs/${h}` },
      ],
      h1Form: {
        platform: "hackerone",
        handle: "",
        providers: ["github", "postman"],
        preset: "bounty",
      },
      type: "",
      lastAutoProgramUrl: "",
      multipleSelection: [],
      formData: {
        ruleType: [],
        content: "",
        matchPattern: "",
        name: "",
        desc: "",
        bountyPlatform: "",
        programHandle: "",
        programUrl: "",
        status: true,
      },
      types: [
        "github",
        "github_repository",
        "github_issue",
        "gist",
        "gitlab",
        "sourcegraph",
        "domain",
        "postman",
        "npm",
        "pypi",
      ],
      typeLabels: {
        github: "github",
        github_repository: "GitHub 仓库（README）",
        github_issue: "github issue/pr",
        gist: "gist",
        gitlab: "gitlab",
        sourcegraph: "sourcegraph",
        domain: "domain",
        postman: "postman",
        npm: "npm 包",
        pypi: "PyPI 包",
      },
    };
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
    buildProgramUrl(platform, handle) {
      const trimmed = String(handle || "").trim();
      if (!trimmed) return "";
      const spec = this.importPlatforms.find((p) => p.value === platform);
      return spec ? spec.url(encodeURIComponent(trimmed)) : "";
    },
    async switchStatus(id, status) {
      status = status ? 1 : 0;
      const res = await switchRule({ id, status });
      if (res) await this.getTableData();
    },
    onSubmit() {
      this.page = 1;
      this.pageSize = 10;
      this.getTableData();
    },
    handleSelectionChange(val) {
      this.multipleSelection = val;
    },
    deleteRow(row) {
      this.$confirm("确定要删除吗?", "提示", {
        confirmButtonText: "确定",
        cancelButtonText: "取消",
        type: "warning",
      })
        .then(() => this.deleteRule(row))
        .catch(() => {});
    },
    confirmDelete() {
      if (!this.multipleSelection.length) {
        this.$message({ type: "warning", message: "请选择要删除的数据" });
        return;
      }
      this.$confirm(
        `确定删除选中的 ${this.multipleSelection.length} 条规则吗？`,
        "批量删除",
        { confirmButtonText: "确定", cancelButtonText: "取消", type: "warning" }
      )
        .then(() => this.onDelete())
        .catch(() => {});
    },
    uploadSuccess() {
      this.$message({ type: "success", message: "规则导入成功" });
      this.getTableData();
    },
    async onDelete() {
      const ids = this.multipleSelection.map((item) => item.ID);
      const res = await deleteRuleByIds({ ids });
      if (res.code === 0) {
        this.$message({ type: "success", message: "删除成功" });
        if (this.tableData.length == ids.length) this.page--;
        await this.getTableData();
      }
    },
    async updateRule(row) {
      const res = await findRule({ ID: row.ID });
      this.type = "update";
      if (res.code === 0) {
        this.formData = res.data.rule;
        this.formData.ruleType = this.formData.ruleType.split(",");
        const expectedAuto = this.buildProgramUrl(
          this.formData.bountyPlatform,
          this.formData.programHandle
        );
        this.lastAutoProgramUrl =
          expectedAuto && (this.formData.programUrl || "").trim() === expectedAuto
            ? expectedAuto
            : "";
        this.dialogFormVisible = true;
      }
    },
    closeDialog() {
      this.dialogFormVisible = false;
      this.lastAutoProgramUrl = "";
      this.formData = {
        ruleType: [],
        content: "",
        matchPattern: "",
        name: "",
        desc: "",
        bountyPlatform: "",
        programHandle: "",
        programUrl: "",
        status: true,
      };
    },
    onBountyMetaChange() {
      const currentUrl = (this.formData.programUrl || "").trim();
      const handle = (this.formData.programHandle || "").trim();
      const canAutoFill =
        !currentUrl || (this.lastAutoProgramUrl && currentUrl === this.lastAutoProgramUrl);
      const nextUrl = this.buildProgramUrl(this.formData.bountyPlatform, handle);
      if (nextUrl) {
        if (canAutoFill) {
          this.formData.programUrl = nextUrl;
          this.lastAutoProgramUrl = nextUrl;
        }
      } else if (this.lastAutoProgramUrl && currentUrl === this.lastAutoProgramUrl) {
        this.formData.programUrl = "";
        this.lastAutoProgramUrl = "";
      }
    },
    async deleteRule(row) {
      const res = await deleteRule({ ID: row.ID });
      if (res.code == 0) {
        this.$message({ type: "success", message: "删除成功" });
        if (this.tableData.length == 1) this.page--;
        await this.getTableData();
      }
    },
    async enterDialog() {
      if ((this.formData.programUrl || "").trim() && !this.safeHttpUrl(this.formData.programUrl)) {
        this.$message.warning("众测提交链接仅支持 http:// 或 https://");
        return;
      }
      const payload = {
        ...this.formData,
        ruleType: Array.isArray(this.formData.ruleType)
          ? this.formData.ruleType.join(",")
          : this.formData.ruleType,
      };
      let res;
      switch (this.type) {
        case "update":
          res = await updateRule(payload);
          break;
        default:
          res = await createRule(payload);
          break;
      }
      if (res.code == 0) {
        this.$message({ type: "success", message: "创建/更改成功" });
        this.closeDialog();
        await this.getTableData();
      }
    },
    openDialog() {
      this.type = "create";
      this.lastAutoProgramUrl = "";
      this.dialogFormVisible = true;
      this.formData.ruleType = [];
    },
    openH1Dialog() {
      this.h1DialogVisible = true;
      if (!this.h1Results.length) {
        this.searchH1();
      }
    },
    onImportPlatformChange() {
      this.h1Form.handle = "";
      this.h1Results = [];
      this.searchH1();
    },
    async searchH1() {
      this.h1Searching = true;
      try {
        const res = await searchHackerOne({
          platform: this.h1Form.platform,
          query: this.h1Query,
          bountyOnly: this.h1BountyOnly,
        });
        if (res.code === 0) {
          this.h1Results = res.data.list || [];
        }
      } finally {
        this.h1Searching = false;
      }
    },
    async submitH1Import() {
      if (!this.h1Form.handle.trim()) {
        this.$message.warning("请选择或输入项目 handle");
        return;
      }
      this.h1Importing = true;
      try {
        const res = await importHackerOne(this.h1Form);
        if (res.code === 0) {
          const d = res.data || {};
          this.$message.success(`导入完成：${d.targets || 0} 个资产，新增 ${d.created || 0} 条规则，跳过 ${d.skipped || 0} 条`);
          this.h1DialogVisible = false;
          await this.getTableData();
        }
      } finally {
        this.h1Importing = false;
      }
    },
  },
  async created() {
    await this.getTableData();
  },
};
</script>

<style scoped>
.rule-status {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  white-space: nowrap;
}

.rule-status__text {
  color: var(--gs-text-secondary);
  font-size: 12px;
}

.rule-table :deep(.el-table__body .cell) {
  line-height: 24px;
}

.h1-search-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.h1-results-list {
  width: 100%;
  max-height: 180px;
  overflow-y: auto;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 6px;
}

.h1-result-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 6px 10px;
  cursor: pointer;
  font-size: 13px;
}

.h1-result-item:hover,
.h1-result-item.active {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}

.h1-meta {
  font-size: 12px;
  opacity: 0.72;
}

.bounty-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.bounty-empty {
  opacity: 0.5;
}
</style>
