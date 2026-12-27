// compute-pilot-desktop 的 ESLint v9 Flat Config。
//
// 三条核心治理规则在此硬化为门禁：
//   1. 受控 Tauri 适配隔离：仅 src/directClient.ts、src/externalLinkGuard.ts、src/main.tsx
//      可以导入 @tauri-apps/*；
//   2. 业务代码禁用 React useEffect：仅允许受控应用入口壳 src/main.tsx；
//   3. 业务代码禁用原生命令式定时器：仅允许受控通信传输层 src/directClient.ts；
//   4. 通用质量基线：@eslint/js 与 typescript-eslint 推荐集 + no-empty + no-unused-vars + 复杂度上限。
//
// 全仓计数同时由 src/contracts/governanceRatchet.contract.test.ts 棘轮复核，
// 复制本模板创建新 App 时请保持业务层零豁免。
import js from '@eslint/js'
import tseslint from 'typescript-eslint'

const SOURCE_FILES = ['src/**/*.{ts,tsx}']
const TEST_FILES = ['src/**/*.test.{ts,tsx}', 'src/testing/**']

// 受控 Tauri 适配层：唯一允许导入 @tauri-apps/* 的底层文件。
const CONTROLLED_TAURI_FILES = [
  'src/directClient.ts',
  'src/externalLinkGuard.ts',
  'src/main.tsx',
]

// 受控生命周期壳与底层传输层：分别定向豁免 useEffect 与原生定时器。
const CONTROLLED_USE_EFFECT_FILES = ['src/main.tsx']
const CONTROLLED_TIMER_FILES = ['src/directClient.ts']

const TAURI_IMPORT_MESSAGE =
  '禁止在受控适配层之外直接导入 @tauri-apps/*（见《客户端宿主与渲染层导入隔离》）；请通过受控适配文件暴露的抽象接口调用系统能力'

const USE_EFFECT_IMPORT_MESSAGE =
  '禁止在业务代码中从 react 导入 useEffect：请在渲染期派生计算、用 key 重置、放到事件回调，或通过 useSyncExternalStore / 受控底层封装订阅外部状态'

const USE_EFFECT_CALL_MESSAGE =
  '禁止在业务代码中调用 useEffect（含 React.useEffect）：请在渲染期派生计算、用 key 重置、放到事件回调，或通过 useSyncExternalStore / 受控底层封装订阅外部状态'

const TIMER_CALL_MESSAGE =
  '禁止在业务代码中直接调用 setTimeout / setInterval / requestAnimationFrame / requestIdleCallback：请改用事件驱动、状态流转或受控底层调度封装'

const tauriImportRestriction = [
  'error',
  {
    patterns: [{ group: ['@tauri-apps/*'], message: TAURI_IMPORT_MESSAGE }],
  },
]

const useEffectImportSyntaxRestriction = [
  'error',
  {
    selector: 'ImportDeclaration[source.value="react"] > ImportSpecifier[imported.name="useEffect"]',
    message: USE_EFFECT_IMPORT_MESSAGE,
  },
]

const useEffectSyntaxRestriction = [
  ...useEffectImportSyntaxRestriction,
  {
    selector: 'CallExpression[callee.name="useEffect"]',
    message: USE_EFFECT_CALL_MESSAGE,
  },
  {
    selector: 'CallExpression[callee.property.name="useEffect"]',
    message: USE_EFFECT_CALL_MESSAGE,
  },
]

const timerSyntaxRestriction = [
  'error',
  {
    selector:
      'CallExpression[callee.name=/^(setTimeout|setInterval|requestAnimationFrame|requestIdleCallback)$/]',
    message: TIMER_CALL_MESSAGE,
  },
  {
    selector:
      'CallExpression[callee.property.name=/^(setTimeout|setInterval|requestAnimationFrame|requestIdleCallback)$/]',
    message: TIMER_CALL_MESSAGE,
  },
]

export default tseslint.config(
  {
    ignores: [
      'dist/**',
      'dist-app/**',
      'node_modules/**',
      'src-tauri/**',
      'backend-go/**',
      '.tmp/**',
      'scripts/**',
      '.dev-tools/**',
    ],
  },
  {
    files: SOURCE_FILES,
    ...js.configs.recommended,
  },
  ...tseslint.configs.recommended.map((config) => ({
    ...config,
    files: SOURCE_FILES,
  })),
  {
    files: SOURCE_FILES,
    languageOptions: {
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-unused-vars': [
        'error',
        {
          argsIgnorePattern: '^_',
          varsIgnorePattern: '^_',
          caughtErrorsIgnorePattern: '^_',
        },
      ],
      '@typescript-eslint/no-floating-promises': 'error',
      '@typescript-eslint/no-misused-promises': 'error',
      'no-empty': ['error', { allowEmptyCatch: false }],
      'complexity': ['error', 15],
      'max-depth': ['error', 4],
    },
  },
  // 业务源码默认三条治理规则全部硬拦截。
  {
    files: SOURCE_FILES,
    ignores: [
      ...TEST_FILES,
      ...CONTROLLED_USE_EFFECT_FILES,
      ...CONTROLLED_TIMER_FILES,
    ],
    rules: {
      'no-restricted-imports': tauriImportRestriction,
      'no-restricted-syntax': [
        ...useEffectSyntaxRestriction,
        ...timerSyntaxRestriction,
      ],
    },
  },
  // 受控入口壳：仅定向豁免 useEffect，定时器照常拦截。
  {
    files: CONTROLLED_USE_EFFECT_FILES,
    rules: {
      'no-restricted-imports': tauriImportRestriction,
      'no-restricted-syntax': timerSyntaxRestriction,
    },
  },
  // 受控通信层：仅定向豁免原生定时器，useEffect 照常拦截。
  {
    files: CONTROLLED_TIMER_FILES,
    rules: {
      'no-restricted-imports': tauriImportRestriction,
      'no-restricted-syntax': useEffectSyntaxRestriction,
    },
  },
  // 受控 Tauri 适配层：仅豁免 @tauri-apps/* 导入，其余治理规则照常。
  {
    files: CONTROLLED_TAURI_FILES,
    rules: {
      'no-restricted-imports': 'off',
    },
  },
)
