<template>
  <div class="sys-settings">
    <header class="settings-header">
      <div class="settings-header__title">
        <h1>系统配置</h1>
        <p class="settings-header__desc">
          管理告警通知、AI 功能开关与外部扫描源；数据库、JWT 与日志等底层项请直接维护 config.yaml。
        </p>
      </div>
      <div class="settings-header__actions">
        <span v-if="hasUnsavedChanges" class="unsaved-pill">有未保存更改</span>
        <el-button v-if="hasUnsavedChanges" @click="resetForm" :disabled="saving">
          还原
        </el-button>
        <el-button type="primary" :loading="saving" @click="update">
          保存配置
        </el-button>
      </div>
    </header>

    <div class="status-strip">
      <button
        type="button"
        class="status-chip"
        :class="{ active: activeTab === 'notify' }"
        @click="activeTab = 'notify'"
      >
        <span class="status-dot" :class="{ on: config.wechat.enable }" />
        <span>企业微信</span>
        <span class="status-state">{{ config.wechat.enable ? '已启用' : '未启用' }}</span>
      </button>
      <button
        type="button"
        class="status-chip"
        :class="{ active: activeTab === 'notify' }"
        @click="activeTab = 'notify'"
      >
        <span class="status-dot" :class="{ on: config.email.enable }" />
        <span>邮件通知</span>
        <span class="status-state">{{ config.email.enable ? '已启用' : '未启用' }}</span>
      </button>
      <button
        type="button"
        class="status-chip"
        :class="{ active: activeTab === 'ai' }"
        @click="activeTab = 'ai'"
      >
        <span
          class="status-dot"
          :class="{ on: Boolean(config.system.aiAnalysisEnabled || config.system.aiReportEnabled) }"
        />
        <span>AI 功能</span>
        <span class="status-state">{{ aiSummary }}</span>
      </button>
      <button
        type="button"
        class="status-chip"
        :class="{ active: activeTab === 'sources' }"
        @click="activeTab = 'sources'"
      >
        <span
          class="status-dot"
          :class="{ on: Boolean(config.system.gitlabBase || config.search['sourcegraph-token'] || config.search.hackeroneToken) }"
        />
        <span>扫描源</span>
        <span class="status-state">{{ sourceSummary }}</span>
      </button>
    </div>

    <el-form :model="config" ref="form" label-position="top" class="settings-form">
      <el-tabs v-model="activeTab" class="settings-tabs">
        <!-- Tab 1: 告警通知 -->
        <el-tab-pane label="告警通知" name="notify">
          <div class="card-stack">
            <section class="setting-card">
              <div class="setting-card__head setting-card__head--solo">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>仅推送已验活高危告警</h2>
                    <el-tag
                      size="small"
                      :type="config.system.notifyVerifiedOnly ? 'success' : 'info'"
                      effect="plain"
                    >
                      {{ config.system.notifyVerifiedOnly ? '已启用' : '全部推送' }}
                    </el-tag>
                  </div>
                  <p class="setting-card__desc">
                    开启后，企业微信和邮件仅推送通过只读验活的真实有效密钥，彻底过滤未验活噪音。
                  </p>
                </div>
                <div class="setting-card__controls">
                  <el-switch v-model="config.system.notifyVerifiedOnly" />
                </div>
              </div>
            </section>

            <section class="setting-card">
              <div class="setting-card__head">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>企业微信机器人</h2>
                    <el-tag
                      size="small"
                      :type="config.wechat.enable ? 'success' : 'info'"
                      effect="plain"
                    >
                      {{ config.wechat.enable ? '已启用' : '未启用' }}
                    </el-tag>
                  </div>
                  <p class="setting-card__desc">发现高危或新增敏感信息时推送到企业微信群机器人。</p>
                </div>
                <div class="setting-card__controls">
                  <el-button
                    size="small"
                    :loading="testingBot"
                    :disabled="!config.wechat.url"
                    @click="sendBot"
                  >
                    发送测试
                  </el-button>
                  <el-switch v-model="config.wechat.enable" />
                </div>
              </div>

              <div class="setting-card__body">
                <el-form-item label="Webhook 地址">
                  <el-input
                    v-model="config.wechat.url"
                    type="password"
                    show-password
                    clearable
                    placeholder="https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."
                  />
                </el-form-item>
              </div>
            </section>

            <section class="setting-card">
              <div class="setting-card__head">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>邮件通知（SMTP）</h2>
                    <el-tag
                      size="small"
                      :type="config.email.enable ? 'success' : 'info'"
                      effect="plain"
                    >
                      {{ config.email.enable ? '已启用' : '未启用' }}
                    </el-tag>
                  </div>
                  <p class="setting-card__desc">通过 SMTP 服务器发送告警邮件，支持填写多个收件人。</p>
                </div>
                <div class="setting-card__controls">
                  <el-button
                    size="small"
                    :loading="testingEmail"
                    :disabled="!config.email.host || !config.email.to"
                    @click="email"
                  >
                    发送测试邮件
                  </el-button>
                  <el-switch v-model="config.email.enable" />
                </div>
              </div>

              <div class="setting-card__body">
                <div class="field-grid two">
                  <el-form-item label="SMTP 服务器">
                    <el-input v-model="config.email.host" placeholder="例如 smtp.qq.com" />
                  </el-form-item>
                  <el-form-item label="端口">
                    <el-input v-model.number="config.email.port" placeholder="例如 465" />
                  </el-form-item>
                  <el-form-item label="发件人邮箱">
                    <el-input v-model="config.email.from" placeholder="sender@example.com" />
                  </el-form-item>
                  <el-form-item label="SMTP 授权码 / 密码">
                    <el-input
                      v-model="config.email.secret"
                      type="password"
                      show-password
                      placeholder="邮箱 SMTP 授权码"
                    />
                  </el-form-item>
                  <el-form-item label="接收者邮箱" class="wide">
                    <el-input
                      v-model="config.email.to"
                      placeholder="多个收件人请用英文逗号分隔，例如 a@example.com,b@example.com"
                    />
                  </el-form-item>
                </div>
              </div>
            </section>
          </div>
        </el-tab-pane>

        <!-- Tab 2: AI 设置 -->
        <el-tab-pane label="AI 设置" name="ai">
          <div class="card-stack">
            <section class="setting-card">
              <div class="setting-card__head setting-card__head--solo">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>AI 入库过滤</h2>
                    <el-tag
                      size="small"
                      :type="config.system.aiAnalysisEnabled ? 'success' : 'info'"
                      effect="plain"
                    >
                      {{ config.system.aiAnalysisEnabled ? '已启用' : '未启用' }}
                    </el-tag>
                  </div>
                  <p class="setting-card__desc">
                    开启后，扫描命中结果入库前由 AI 判定真伪，过滤误报噪音；若 AI 异常则自动降级放行，避免漏报。
                  </p>
                </div>
                <div class="setting-card__controls">
                  <el-switch v-model="config.system.aiAnalysisEnabled" />
                </div>
              </div>
            </section>

            <section class="setting-card">
              <div class="setting-card__head setting-card__head--solo">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>AI 润色与报告生成</h2>
                    <el-tag
                      size="small"
                      :type="config.system.aiReportEnabled ? 'success' : 'info'"
                      effect="plain"
                    >
                      {{ config.system.aiReportEnabled ? '已启用' : '未启用' }}
                    </el-tag>
                  </div>
                  <p class="setting-card__desc">
                    开启后，提交众测报告时由 AI 自动润色标题、复现步骤与影响说明；关闭则直接使用标准模板草稿。
                  </p>
                </div>
                <div class="setting-card__controls">
                  <el-switch v-model="config.system.aiReportEnabled" />
                </div>
              </div>
            </section>

            <section class="setting-card">
              <div class="setting-card__head">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>AI Provider 配置</h2>
                  </div>
                  <p class="setting-card__desc">
                    兼容 OpenAI Chat Completions 协议，供 AI 入库过滤与报告润色共用；支持按顺序配置多个主备 Provider。
                  </p>
                </div>
                <div class="setting-card__controls">
                  <el-button size="small" :loading="testingAI" @click="testAI">
                    测试 AI 配置
                  </el-button>
                </div>
              </div>

              <div class="setting-card__body">
                <div class="provider-list">
                <div
                  v-for="(provider, index) in config.system.aiProviders"
                  :key="index"
                  class="provider-card"
                >
                  <div class="provider-card__head">
                    <div class="provider-card__badge">
                      <span class="provider-index">#{{ index + 1 }}</span>
                      <span>{{ index === 0 ? '主 Provider' : `备用 Provider ${index}` }}</span>
                    </div>
                    <el-button
                      link
                      type="danger"
                      size="small"
                      :disabled="config.system.aiProviders.length <= 1"
                      @click="removeAIProvider(index)"
                    >
                      删除
                    </el-button>
                  </div>
                  <div class="field-grid two">
                    <el-form-item label="平台预设">
                      <el-select
                        :model-value="getAIPreset(provider.server)?.key || 'custom'"
                        @change="applyAIPreset(provider, $event)"
                      >
                        <el-option
                          v-for="preset in aiProviderPresets"
                          :key="preset.key"
                          :label="preset.label"
                          :value="preset.key"
                        />
                        <el-option label="自定义" value="custom" />
                      </el-select>
                    </el-form-item>
                    <el-form-item label="名称">
                      <el-input v-model="provider.name" placeholder="例如 primary" />
                    </el-form-item>
                    <el-form-item label="模型名称">
                      <el-select
                        v-model="provider.model"
                        filterable
                        allow-create
                        default-first-option
                        placeholder="选择或输入模型名称"
                      >
                        <el-option
                          v-for="model in getAIModels(provider.server)"
                          :key="model"
                          :label="model"
                          :value="model"
                        />
                      </el-select>
                    </el-form-item>
                    <el-form-item label="API Token">
                      <el-input
                        v-model="provider.token"
                        type="password"
                        show-password
                        placeholder="sk-..."
                      />
                    </el-form-item>
                    <el-form-item label="Chat Completions 地址" class="wide">
                      <el-input
                        v-model="provider.server"
                        placeholder="https://api.openai.com/v1/chat/completions"
                      />
                    </el-form-item>
                  </div>
                </div>
              </div>

              <el-button class="add-provider-btn" plain @click="addAIProvider">
                + 添加备用 AI Provider
              </el-button>
              </div>
            </section>
          </div>
        </el-tab-pane>

        <!-- Tab 3: 扫描源设置 -->
        <el-tab-pane label="扫描源设置" name="sources">
          <div class="card-stack">
            <section class="setting-card">
              <div class="setting-card__head">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>GitLab</h2>
                  </div>
                  <p class="setting-card__desc">
                    配置自建 GitLab 实例地址；访问令牌请在左侧「令牌管理」页面维护。
                  </p>
                </div>
              </div>
              <div class="setting-card__body">
                <el-form-item label="GitLab 实例地址">
                  <el-input
                    v-model="config.system.gitlabBase"
                    clearable
                    placeholder="例如 https://gitlab.example.com"
                  />
                </el-form-item>
              </div>
            </section>

            <section class="setting-card">
              <div class="setting-card__head">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>Sourcegraph</h2>
                  </div>
                  <p class="setting-card__desc">
                    配置 Sourcegraph 实例与访问令牌，避免云机房 IP 无令牌查询时触发 403 防火墙拦截。
                  </p>
                </div>
              </div>
              <div class="setting-card__body">
                <div class="field-grid two">
                  <el-form-item label="Sourcegraph 地址">
                    <el-input
                      v-model="config.search['sourcegraph-url']"
                      clearable
                      placeholder="默认 https://sourcegraph.com"
                    />
                  </el-form-item>
                  <el-form-item label="Sourcegraph Token">
                    <el-input
                      v-model="config.search['sourcegraph-token']"
                      type="password"
                      show-password
                      clearable
                      placeholder="sgp_..."
                    />
                  </el-form-item>
                </div>
              </div>
            </section>

            <section class="setting-card">
              <div class="setting-card__head">
                <div class="setting-card__meta">
                  <div class="setting-card__title-row">
                    <h2>HackerOne API（可选）</h2>
                  </div>
                  <p class="setting-card__desc">
                    选填。用于在「规则管理 → 从 HackerOne 导入」拉取私密邀请项目 Scope；导入公开项目无需配置。
                  </p>
                </div>
              </div>
              <div class="setting-card__body">
                <div class="field-grid two">
                  <el-form-item label="HackerOne Username">
                    <el-input
                      v-model="config.search.hackeroneUsername"
                      clearable
                      placeholder="HackerOne 账号用户名"
                    />
                  </el-form-item>
                  <el-form-item label="HackerOne API Token">
                    <el-input
                      v-model="config.search.hackeroneToken"
                      type="password"
                      show-password
                      clearable
                      placeholder="在 HackerOne Settings -> API Token 生成"
                    />
                  </el-form-item>
                </div>
              </div>
            </section>
          </div>
        </el-tab-pane>
      </el-tabs>
    </el-form>
  </div>
</template>

<script>
import { getSystemConfig, setSystemConfig, testAIConfig } from "@/api/system";
import { emailTest, botTest } from "@/api/email";

const AI_PROVIDER_PRESETS = [
  {
    key: "gemini",
    label: "Google Gemini",
    server: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
    models: ["gemini-3.8-flash", "gemini-3.5-flash-lite", "gemini-4-hydrogen", "gemini-4-neon", "gemini-4-carbon"],
  },
  {
    key: "deepseek",
    label: "DeepSeek",
    server: "https://api.deepseek.com/v1/chat/completions",
    models: ["deepseek-flash", "deepseek-v4-pro"],
  },
  {
    key: "openai",
    label: "OpenAI",
    server: "https://api.openai.com/v1/chat/completions",
    models: ["gpt-6-luna", "gpt-6.1-terra", "gpt-6.2-sol", "gpt-6.3-astra"],
  },
  {
    key: "openrouter",
    label: "OpenRouter",
    server: "https://openrouter.ai/api/v1/chat/completions",
    models: ["google/gemini-3.8-flash", "deepseek/deepseek-v4.1-flash", "openai/gpt-6-luna", "google/gemini-4-neon"],
  },
  {
    key: "ollama",
    label: "Ollama (本地)",
    server: "http://localhost:11434/v1/chat/completions",
    models: ["qwen3.8:27b", "qwen3.5:9b", "qwen4:35b-a3b", "gemma4:12b"],
  },
];

export default {
  name: "Config",
  data() {
    return {
      activeTab: "notify",
      aiProviderPresets: AI_PROVIDER_PRESETS,
      config: {
        system: { aiProviders: [], aiAnalysisEnabled: false, aiReportEnabled: false, notifyVerifiedOnly: false, gitlabBase: "" },
        jwt: {},
        casbin: {},
        mysql: {},
        zap: {},
        local: {},
        email: { enable: false },
        wechat: { enable: false },
        search: { "sourcegraph-url": "", "sourcegraph-token": "", hackeroneUsername: "", hackeroneToken: "" },
        captcha: {},
      },
      savedSnapshot: "",
      saving: false,
      testingAI: false,
      testingEmail: false,
      testingBot: false,
    };
  },
  computed: {
    hasUnsavedChanges() {
      if (!this.savedSnapshot) return false;
      return JSON.stringify(this.config) !== this.savedSnapshot;
    },
    aiSummary() {
      const enabled = [];
      if (this.config.system?.aiAnalysisEnabled) enabled.push("过滤");
      if (this.config.system?.aiReportEnabled) enabled.push("润色");
      return enabled.length ? enabled.join(" / ") : "未启用";
    },
    sourceSummary() {
      const enabled = [];
      if (this.config.system?.gitlabBase) enabled.push("GitLab");
      if (this.config.search?.["sourcegraph-token"]) enabled.push("Sourcegraph");
      if (this.config.search?.hackeroneToken) enabled.push("HackerOne");
      return enabled.length ? enabled.join(" / ") : "默认";
    },
  },
  async created() {
    await this.initForm();
  },
  methods: {
    async initForm() {
      const res = await getSystemConfig();
      if (res.code === 0) {
        const incoming = res.data.config || {};
        this.config = {
          ...this.config,
          ...incoming,
          system: { ...this.config.system, ...(incoming.system || {}) },
          email: { ...this.config.email, ...(incoming.email || {}) },
          wechat: { ...this.config.wechat, ...(incoming.wechat || {}) },
          search: { ...this.config.search, ...(incoming.search || {}) },
        };
        this.normalizeAIProviders();
        this.savedSnapshot = JSON.stringify(this.config);
      }
    },
    normalizeAIProviders() {
      if (!Array.isArray(this.config.system.aiProviders) || this.config.system.aiProviders.length === 0) {
        this.config.system.aiProviders = [{
          name: "primary",
          server: this.config.system.aiServer || "",
          token: this.config.system.aiToken || "",
          model: this.config.system.model || "",
        }];
      }
    },
    resetForm() {
      if (!this.savedSnapshot) return;
      this.config = JSON.parse(this.savedSnapshot);
      this.$message.info("已还原为上次保存的配置");
    },
    addAIProvider() {
      this.config.system.aiProviders.push({ name: "", server: "", token: "", model: "" });
    },
    getAIPreset(server) {
      return AI_PROVIDER_PRESETS.find((item) => item.server === server);
    },
    getAIModels(server) {
      const preset = this.getAIPreset(server);
      return preset ? preset.models : AI_PROVIDER_PRESETS.flatMap((item) => item.models);
    },
    applyAIPreset(provider, key) {
      const preset = AI_PROVIDER_PRESETS.find((item) => item.key === key);
      if (!preset) return;
      if (!provider.name || provider.name === "primary" || AI_PROVIDER_PRESETS.some((item) => item.key === provider.name)) {
        provider.name = preset.key;
      }
      provider.server = preset.server;
      provider.model = preset.models[0];
    },
    removeAIProvider(index) {
      if (this.config.system.aiProviders.length > 1) {
        this.config.system.aiProviders.splice(index, 1);
      }
    },
    async update() {
      this.saving = true;
      try {
        const res = await setSystemConfig({ config: this.config });
        if (res.code === 0) {
          this.$message.success("配置已保存");
          await this.initForm();
        }
      } finally {
        this.saving = false;
      }
    },
    async ensureSavedBeforeTest() {
      if (!this.hasUnsavedChanges) return true;
      const res = await setSystemConfig({ config: this.config });
      if (res.code === 0) {
        this.savedSnapshot = JSON.stringify(this.config);
        return true;
      }
      return false;
    },
    async testAI() {
      this.testingAI = true;
      try {
        const res = await testAIConfig({ config: this.config });
        if (res.code === 0) {
          this.$message.success(res.msg || "AI 配置测试成功");
        } else {
          const results = res.data && res.data.results ? res.data.results : [];
          const failed = results.filter((item) => !item.success).map((item) => item.name).join(", ");
          this.$message.error(`${res.msg || "AI 配置测试失败"}${failed ? `（失败: ${failed}）` : ""}`);
        }
      } catch (e) {
        this.$message.error("AI 配置测试请求失败");
      } finally {
        this.testingAI = false;
      }
    },
    async email() {
      this.testingEmail = true;
      try {
        if (!(await this.ensureSavedBeforeTest())) return;
        const res = await emailTest();
        if (res.code === 0) {
          this.$message.success("测试邮件发送成功");
        } else {
          this.$message.error(res.msg || "测试邮件发送失败");
        }
      } catch (e) {
        this.$message.error("测试邮件请求失败");
      } finally {
        this.testingEmail = false;
      }
    },
    async sendBot() {
      this.testingBot = true;
      try {
        if (!(await this.ensureSavedBeforeTest())) return;
        const res = await botTest();
        if (res.code === 0) {
          this.$message.success("企业微信测试消息发送成功");
        } else {
          this.$message.error(res.msg || "企业微信测试消息发送失败");
        }
      } catch (e) {
        this.$message.error("企业微信测试请求失败");
      } finally {
        this.testingBot = false;
      }
    },
  },
};
</script>

<style scoped lang="scss">
.sys-settings {
  max-width: 960px;
  margin: 0 auto;
  color: var(--gs-text);
}

.settings-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 18px;

  h1 {
    margin: 0 0 6px;
    font-size: 20px;
    font-weight: 600;
    line-height: 1.3;
    color: var(--gs-text);
  }
}

.settings-header__desc {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--gs-text-secondary);
}

.settings-header__actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-shrink: 0;
}

.unsaved-pill {
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 500;
  color: var(--gs-warning);
  background: color-mix(in srgb, var(--gs-warning) 14%, transparent);
}

.status-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 18px;
}

.status-chip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--gs-border);
  border-radius: var(--gs-radius);
  background: var(--gs-bg-card);
  color: var(--gs-text);
  font-size: 13px;
  cursor: pointer;
  transition: border-color 0.15s ease, background-color 0.15s ease;

  &:hover {
    border-color: var(--gs-border-strong);
    background: var(--gs-bg-subtle);
  }

  &.active {
    border-color: var(--gs-border-strong);
  }
}

.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--gs-text-muted);
  flex-shrink: 0;

  &.on {
    background: var(--gs-success);
  }
}

.status-state {
  margin-left: auto;
  font-size: 12px;
  color: var(--gs-text-secondary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.settings-tabs {
  :deep(.el-tabs__header) {
    margin-bottom: 18px;
  }

  :deep(.el-tabs__nav-wrap::after) {
    background-color: var(--gs-border);
  }
}

.card-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.setting-card {
  border: 1px solid var(--gs-border);
  border-radius: var(--gs-radius-lg);
  background: var(--gs-bg-card);
  overflow: hidden;
}

.setting-card__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding: 18px 20px 14px;
  border-bottom: 1px solid var(--gs-border);

  &.setting-card__head--solo {
    padding-bottom: 18px;
    border-bottom: none;
  }
}

.setting-card__meta {
  min-width: 0;
}

.setting-card__title-row {
  display: flex;
  align-items: center;
  gap: 10px;

  h2 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
    color: var(--gs-text);
  }
}

.setting-card__desc {
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--gs-text-secondary);
}

.setting-card__controls {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-shrink: 0;
}

.setting-card__body {
  padding: 18px 20px 20px;
}

.field-grid {
  display: grid;
  gap: 16px 18px;

  &.two {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.wide {
  grid-column: 1 / -1;
}

.provider-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.provider-card {
  padding: 16px;
  border: 1px solid var(--gs-border);
  border-radius: var(--gs-radius);
  background: var(--gs-bg-subtle);
}

.provider-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
}

.provider-card__badge {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--gs-text);
}

.provider-index {
  padding: 1px 7px;
  border-radius: 4px;
  font-family: var(--gs-font-mono);
  font-size: 11px;
  color: var(--gs-text-secondary);
  background: var(--gs-bg-card);
  border: 1px solid var(--gs-border);
}

.add-provider-btn {
  margin-top: 14px;
  width: 100%;
  border-style: dashed;
}

:deep(.el-form-item) {
  margin-bottom: 0;
}

:deep(.el-form-item__label) {
  height: auto;
  margin-bottom: 6px;
  padding: 0;
  color: var(--gs-text-secondary);
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.4;
}

:deep(.el-input),
:deep(.el-select),
:deep(.el-input-number) {
  width: 100%;
}

@media screen and (max-width: 900px) {
  .status-strip {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media screen and (max-width: 680px) {
  .settings-header,
  .setting-card__head {
    flex-direction: column;
    align-items: stretch;
  }

  .settings-header__actions,
  .setting-card__controls {
    justify-content: flex-end;
  }

  .field-grid.two {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
