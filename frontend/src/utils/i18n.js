export const messages = {
  zh: {
    subtitle: 'Apple Glassmorphism 网络遥测与测速台',
    cpu: 'CPU',
    mem: '内存',
    tx: '出站',
    quotaRemaining: '今日剩余配额',
    quotaUnlimited: '今日配额不限',
    toggleTheme: '切换明暗主题',
    toggleLang: 'Switch to English',

    // Modes
    modeStandard: '标准综合',
    modeCompare: '单 / 多线程对比',
    modeEndurance: '30s 稳定性长测',
    modeTtfb: '小文件并发 TTFB',

    // Actions & status
    startTest: '开始测速',
    retest: '重新测速',
    stopTest: '停止测速',
    readyHint: '就绪 · 点击开始全面探测链路带宽、并发 TTFB 与满载缓冲膨胀',
    testingHint: '正在运行遥测管线',
    completedHint: '测速完成',
    abortedHint: '测速已手动停止',
    tokenRequired: '私有节点已启用 Token 鉴权，请输入有效分享 Token 后开始测速',
    tokenPlaceholder: '输入分享 Token (sun_...)',

    // Phases
    phaseIdlePing: '空载延迟探测 (WebSocket)',
    phaseTtfb: '小文件并发 TTFB 探测',
    phaseDownloadSingle: '单线程下载基准',
    phaseDownloadMulti: '多线程下载 + WS 满载延迟',
    phaseDownloadEndurance: '30s 稳定性长测 + WS 满载延迟',
    phaseUpload: '多线程上传 + WS 满载延迟',

    // Hero KPIs
    downloadTitle: '下行吞吐 (Download)',
    uploadTitle: '上行吞吐 (Upload)',
    singleThread: '单线程',
    multiThread: '多线程',
    scalingRatio: '并发增益',
    peak: '峰值',
    sustained: '稳态均值',
    stabilityIndex: '30s 稳定度',
    stabilityCv: '波动率 CV',

    // Chart
    chartTitle: '实时光感遥测曲线',
    chartThroughput: '吞吐率 (Mbps)',
    chartLoadedRtt: 'WS 满载延迟 (ms)',
    chartEmpty: '点击“开始测速”实时绘制吞吐率与 WebSocket 防阻塞延迟波形',
    wsProtected: 'WS 独立通道防阻塞',

    // Latency & Bufferbloat
    idleLatency: '空载延迟 (Idle)',
    dlLatency: '下载满载延迟',
    ulLatency: '上传满载延迟',
    jitter: '抖动',
    loss: '丢包率',
    bufferbloat: '缓冲膨胀',
    ttfbSummary: '并发 TTFB (P50 / P95)',

    // TTFB panel
    ttfbPanelTitle: '小文件并发 TTFB 分布',
    ttfbPanelDesc: '通过 Resource Timing 剥离浏览器排队开销，精准衡量首字节响应能力',
    ttfbSamples: '样本数',
    ttfbMin: '最快',
    ttfbP50: 'P50 中位',
    ttfbP95: 'P95 尾延迟',
    ttfbMax: '最慢',

    // Node Info & Vitals
    nodeCardTitle: '节点拓扑与实时遥测',
    visitorLabel: '访客节点',
    serverLabel: '服务端节点',
    visitorIp: '访客 IP / 协议栈',
    httpProto: '传输协议',
    nodeLocation: '节点位置 / 服务商',
    dailyQuota: '今日全站流量配额',
    ipHourlyQuota: '本 IP 小时配额',
    vitalsTitle: 'VPS 实时体检 (/api/vitals SSE)',
    cpuSteal: 'CPU 占用 / Steal',
    load1: '系统负载 Load1',
    netRx: '网卡入站 (RX)',
    netTx: '网卡出站 (TX)',
    memUsage: '内存占用',
    backendConnecting: '正在连接 Go 遥测后端...'
  },
  en: {
    subtitle: 'Apple Glassmorphism Network Telemetry',
    cpu: 'CPU',
    mem: 'MEM',
    tx: 'TX',
    quotaRemaining: 'Daily Quota Left',
    quotaUnlimited: 'Unlimited Quota',
    toggleTheme: 'Toggle Light / Dark',
    toggleLang: '切换中文',

    modeStandard: 'Standard Suite',
    modeCompare: '1T vs Multi-Thread',
    modeEndurance: '30s Endurance',
    modeTtfb: 'Concurrent TTFB',

    startTest: 'Start Test',
    retest: 'Run Again',
    stopTest: 'Stop Test',
    readyHint: 'Ready · Probe throughput, concurrent TTFB & WS anti-blocking bufferbloat',
    testingHint: 'Telemetry Pipeline Active',
    completedHint: 'Telemetry Complete',
    abortedHint: 'Test Stopped by User',
    tokenRequired: 'Private token mode enabled. Enter a valid share token to run tests.',
    tokenPlaceholder: 'Enter Share Token (sun_...)',

    phaseIdlePing: 'Idle Latency Probe (WS)',
    phaseTtfb: 'Concurrent Small-File TTFB',
    phaseDownloadSingle: 'Single-Thread Download',
    phaseDownloadMulti: 'Multi-Thread Download + WS Ping',
    phaseDownloadEndurance: '30s Stability Download + WS Ping',
    phaseUpload: 'Multi-Thread Upload + WS Ping',

    downloadTitle: 'Download Throughput',
    uploadTitle: 'Upload Throughput',
    singleThread: '1-Thread',
    multiThread: 'Multi-Thread',
    scalingRatio: 'Scaling',
    peak: 'Peak',
    sustained: 'Sustained',
    stabilityIndex: '30s Stability',
    stabilityCv: 'CV%',

    chartTitle: 'Luminous Telemetry Waveform',
    chartThroughput: 'Throughput (Mbps)',
    chartLoadedRtt: 'WS Loaded RTT (ms)',
    chartEmpty: 'Click "Start Test" to stream live throughput & anti-blocking WS latency',
    wsProtected: 'Dedicated WS Anti-Blocking',

    idleLatency: 'Idle Latency',
    dlLatency: 'Download Loaded',
    ulLatency: 'Upload Loaded',
    jitter: 'Jitter',
    loss: 'Loss',
    bufferbloat: 'Bufferbloat',
    ttfbSummary: 'Concurrent TTFB (P50 / P95)',

    ttfbPanelTitle: 'Small-File Concurrent TTFB Distribution',
    ttfbPanelDesc: 'Uses Resource Timing API to isolate true server & network TTFB under concurrency',
    ttfbSamples: 'Samples',
    ttfbMin: 'Min',
    ttfbP50: 'Median P50',
    ttfbP95: 'Tail P95',
    ttfbMax: 'Max',

    nodeCardTitle: 'Node Topology & Live Vitals',
    visitorLabel: 'Visitor',
    serverLabel: 'VPS Node',
    visitorIp: 'Visitor IP / Stack',
    httpProto: 'Protocol',
    nodeLocation: 'Location / Provider',
    dailyQuota: 'Daily Server Quota',
    ipHourlyQuota: 'Hourly IP Quota',
    vitalsTitle: 'Live VPS Vitals (/api/vitals SSE)',
    cpuSteal: 'CPU Usage / Steal',
    load1: 'System Load1',
    netRx: 'NIC Inbound (RX)',
    netTx: 'NIC Outbound (TX)',
    memUsage: 'Memory Usage',
    backendConnecting: 'Connecting to Go telemetry backend...'
  }
}

export function t(lang, key) {
  return messages[lang]?.[key] ?? messages.zh[key] ?? key
}
