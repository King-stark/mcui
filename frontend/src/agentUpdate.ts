import type { NodeItem } from './api';
import { tr } from './i18n';

export function updateUnavailableReason(node: NodeItem): string {
  if (node.agentUpdateState === 'updating') return tr('正在更新', 'Updating');
  if (!node.online) return tr('节点离线', 'Offline');
  if (node.os !== 'linux' || !['amd64', 'arm64'].includes(node.arch)) return tr('不支持此平台', 'Unsupported platform');
  if (!node.latestAgentVersion) return tr('暂无版本信息', 'No release information');
  if (!node.agentUpdateAvailable) return node.agentVersion === node.latestAgentVersion
    ? tr('已是最新版本', 'Up to date') : tr('无可用更新', 'No update available');
  if (!node.agentCanSelfUpdate) return tr('需手动更新', 'Manual update required');
  return '';
}

export function canUpdateAgent(node: NodeItem): boolean {
  return !updateUnavailableReason(node);
}
