<template>
  <div>
    <div class="search-term">
      <el-form :inline="true" :model="searchInfo" class="demo-form-inline">
        <el-form-item label="请求方法">
          <el-input placeholder="搜索条件" v-model="searchInfo.method"></el-input>
        </el-form-item>
        <el-form-item label="请求路径">
          <el-input placeholder="搜索条件" v-model="searchInfo.path"></el-input>
        </el-form-item>
        <el-form-item label="结果状态码">
          <el-input placeholder="搜索条件" v-model="searchInfo.status"></el-input>
        </el-form-item>
        <el-form-item>
          <el-button @click="onSubmit" type="primary">查询</el-button>
          <el-button
            type="danger"
            :disabled="multipleSelection.length === 0"
            @click="confirmDelete"
          >
            批量删除
          </el-button>
        </el-form-item>
      </el-form>
    </div>
    <el-table
      :data="tableData"
      @selection-change="handleSelectionChange"
      border
      ref="multipleTable"
      stripe
      style="width: 100%"
      tooltip-effect="dark"
    >
      <el-table-column type="selection" width="55"></el-table-column>
      <el-table-column label="操作人" width="140">
        <template #default="scope">
          <div>{{scope.row.user.userName}}({{scope.row.user.nickName}})</div>
        </template>
      </el-table-column>
      <el-table-column label="日期" width="180">
        <template #default="scope">{{ formatDate(scope.row.CreatedAt) }}</template>
      </el-table-column>
      <el-table-column label="状态码" prop="status" width="120">
        <template #default="scope">
          <div>
            <el-tag type="success">{{ scope.row.status }}</el-tag>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="请求ip" prop="ip" width="120"></el-table-column>
      <el-table-column label="请求方法" prop="method" width="120"></el-table-column>
      <el-table-column label="请求路径" prop="path" width="240"></el-table-column>
      <el-table-column label="请求" prop="path" width="80">
        <template #default="scope">
          <div>
            <el-popover placement="top-start" trigger="hover" v-if="scope.row.body">
              <div class="popover-box">
                <pre>{{fmtBody(scope.row.body)}}</pre>
              </div>
              <template #reference><el-link type="primary" :underline="false">查看</el-link></template>
            </el-popover>

            <span v-else>无</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="响应" prop="path" width="80">
        <template #default="scope">
          <div>
            <el-popover placement="top-start" trigger="hover" v-if="scope.row.resp">
              <div class="popover-box">
                <pre>{{fmtBody(scope.row.resp)}}</pre>
              </div>
              <template #reference><el-link type="primary" :underline="false">查看</el-link></template>
            </el-popover>
            <span v-else>无</span>
          </div>
        </template>
      </el-table-column>
      <el-table-column label="操作" width="110">
        <template #default="scope">
          <el-button size="small" type="danger" @click="confirmDeleteRow(scope.row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>
    <el-pagination
      :current-page="page"
      :page-size="pageSize"
      :page-sizes="[10, 30, 50, 100]"
      :style="{float:'right',padding:'20px'}"
      :total="total"
      @current-change="handleCurrentChange"
      @size-change="handleSizeChange"
      layout="total, sizes, prev, pager, next, jumper"
    ></el-pagination>
  </div>
</template>

<script>
import {
  deleteSysOperationRecord,
  getSysOperationRecordList,
  deleteSysOperationRecordByIds
} from "@/api/sysOperationRecord";
import { formatDate } from "@/utils/date";
import infoList from "@/mixins/infoList";

export default {
  name: "SysOperationRecord",
  mixins: [infoList],
  data() {
    return {
      listApi: getSysOperationRecordList,
      dialogFormVisible: false,
      type: "",
      multipleSelection: [],
      formData: {
        ip: null,
        method: null,
        path: null,
        status: null,
        latency: null,
        agent: null,
        error_message: null,
        user_id: null
      }
    };
  },
  methods: {
    formatDate,
    onSubmit() {
      this.page = 1;
      this.pageSize = 10;
      this.getTableData();
    },
    handleSelectionChange(val) {
      this.multipleSelection = val;
    },
    confirmDelete() {
      if (!this.multipleSelection.length) {
        this.$message({ type: "warning", message: "请选择要删除的数据" });
        return;
      }
      this.$confirm(
        `确定删除选中的 ${this.multipleSelection.length} 条操作记录吗？`,
        "批量删除",
        { confirmButtonText: "确定", cancelButtonText: "取消", type: "warning" }
      )
        .then(() => this.onDelete())
        .catch(() => {});
    },
    confirmDeleteRow(row) {
      this.$confirm("确定要删除这条操作记录吗？", "提示", {
        confirmButtonText: "确定",
        cancelButtonText: "取消",
        type: "warning"
      })
        .then(() => this.deleteSysOperationRecord(row))
        .catch(() => {});
    },
    async onDelete() {
      const ids = this.multipleSelection.map(item => item.ID);
      const res = await deleteSysOperationRecordByIds({ ids });
      if (res.code == 0) {
        this.$message({
          type: "success",
          message: "删除成功"
        });
        if (this.tableData.length == ids.length && this.page > 1) {
          this.page--;
        }
        this.getTableData();
      }
    },
    async deleteSysOperationRecord(row) {
      const res = await deleteSysOperationRecord({ ID: row.ID });
      if (res.code == 0) {
        this.$message({
          type: "success",
          message: "删除成功"
        });
        if (this.tableData.length == 1 && this.page > 1) {
          this.page--;
        }
        this.getTableData();
      }
    },
    fmtBody(value) {
      try {
        return JSON.parse(value);
      } catch (err) {
        return value;
      }
    }
  },
  created() {
    this.getTableData();
  }
};
</script>

<style lang="scss">
.table-expand {
  padding-left: 60px;
  font-size: 0;
  label {
    width: 90px;
    color: #99a9bf;
    .el-form-item {
      margin-right: 0;
      margin-bottom: 0;
      width: 50%;
    }
  }
}
.popover-box {
  background: #112435;
  color: #f08047;
  height: 600px;
  width: 420px;
  overflow: auto;
}
.popover-box::-webkit-scrollbar {
  display: none; /* Chrome Safari */
}
</style>