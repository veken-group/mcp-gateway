import type { NotificationRecord } from '../types/notification';

type NotificationEvent = Pick<NotificationRecord, 'kind' | 'phase' | 'subject'>;

/** Explain the event separately from mail delivery status and the raw subject. */
export function notificationPresentation(event: NotificationEvent): { title: string; changes?: string } {
  if (event.kind === 'toolChange') {
    const title = event.subject.includes('[已自动发布]')
      ? '工具更新已自动发布'
      : event.subject.includes('[待手动发布]')
        ? '工具有更新，等待发布'
        : '发现工具新版本';
    const counts = event.subject.match(/(?:^|\s)\+(\d+)\s+~(\d+)\s+-(\d+)\s*$/);
    if (!counts) return { title };
    const changes = ['新增', '更新', '移除']
      .map((label, index) => Number(counts[index + 1]) > 0 ? `${label} ${counts[index + 1]} 项` : '')
      .filter(Boolean).join(' · ');
    return { title, changes: changes || undefined };
  }
  const titles: Record<string, Record<string, string>> = {
    health: { alert: '服务健康检查异常', reminder: '服务仍未恢复', recovery: '服务恢复正常' },
    sync: { alert: '工具同步失败', reminder: '工具同步仍未成功', recovery: '工具同步恢复正常' },
    circuit: { alert: '调用保护已触发熔断', reminder: '调用熔断仍未解除', recovery: '调用熔断已解除' },
    queue: { alert: '请求持续排队', reminder: '请求仍在持续排队', recovery: '请求排队已恢复' },
  };
  return { title: titles[event.kind]?.[event.phase] || event.subject || '系统通知' };
}
