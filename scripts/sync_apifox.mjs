#!/usr/bin/env node
/**
 * 将本地 OpenAPI 3.0 文档覆盖同步到 Apifox 项目。
 *
 * 默认读取（均已加入 .gitignore，不入库）：
 *   - 凭证配置：docs/apifox/apifox.local.json（字段：project_id, apifox_token）
 *   - 接口文档：docs/apifox/exam-theory.openapi.json
 *
 * 用法示例：
 *   node scripts/sync_apifox.mjs
 *   node scripts/sync_apifox.mjs --project 9107238 --spec docs/apifox/exam-theory.openapi.json --token afxp_xxx
 */
import fs from "node:fs";
import path from "node:path";

function parseArgs(argv) {
  const args = {};
  for (let i = 0; i < argv.length; i++) {
    const key = argv[i];
    if (key.startsWith("--")) {
      const name = key.slice(2);
      const val = argv[i + 1];
      if (val && !val.startsWith("--")) {
        args[name] = val;
        i++;
      } else {
        args[name] = "true";
      }
    }
  }
  return args;
}

function loadLocalConfig(configPath) {
  if (!fs.existsSync(configPath)) {
    return {};
  }
  try {
    return JSON.parse(fs.readFileSync(configPath, "utf8"));
  } catch (err) {
    console.error(`错误：解析本地配置文件失败 (${configPath}):`, err.message);
    process.exit(1);
  }
}

const args = parseArgs(process.argv.slice(2));
const configPath = path.resolve(args.config || "docs/apifox/apifox.local.json");
const localCfg = loadLocalConfig(configPath);

const token = (args.token || process.env.APIFOX_TOKEN || localCfg.apifox_token || "").trim();
const projectId = String(args.project || process.env.APIFOX_PROJECT_ID || localCfg.project_id || "9107238").trim();
const specPath = path.resolve(args.spec || "docs/apifox/exam-theory.openapi.json");
const apiVersion = (args.version || "2024-03-28").trim();

if (!token) {
  console.error(
    `错误：缺少 Apifox Access Token。请在 ${configPath} 配置 apifox_token，或设置环境变量 APIFOX_TOKEN / 传入 --token 参数。`
  );
  process.exit(1);
}

if (!fs.existsSync(specPath)) {
  console.error(`错误：找不到 OpenAPI 文档文件：${specPath}`);
  process.exit(1);
}

const specText = fs.readFileSync(specPath, "utf8");
// 校验 JSON 合法性
JSON.parse(specText);

const endpoint = `https://api.apifox.com/v1/projects/${encodeURIComponent(projectId)}/import-openapi?locale=zh-CN`;

const payload = {
  input: specText,
  options: {
    targetEndpointFolderId: 0,
    targetSchemaFolderId: 0,
    endpointOverwriteBehavior: "OVERWRITE_EXISTING",
    schemaOverwriteBehavior: "OVERWRITE_EXISTING",
    updateFolderOfChangedEndpoint: true,
    prependBasePath: false,
  },
};

console.log(`正在同步 ${path.relative(process.cwd(), specPath)} 到 Apifox 项目 ${projectId} ...`);

const res = await fetch(endpoint, {
  method: "POST",
  headers: {
    "X-Apifox-Api-Version": apiVersion,
    Authorization: `Bearer ${token}`,
    "Content-Type": "application/json",
  },
  body: JSON.stringify(payload),
});

const text = await res.text();
let body;
try {
  body = JSON.parse(text);
} catch {
  body = text;
}

if (!res.ok) {
  console.error(`同步失败 (HTTP ${res.status}):`, typeof body === "string" ? body : JSON.stringify(body, null, 2));
  process.exit(1);
}

console.log("同步成功！Apifox 返回结果：");
console.log(typeof body === "string" ? body : JSON.stringify(body, null, 2));
