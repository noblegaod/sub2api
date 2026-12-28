import moderationUsers from './moderationUsers'
import groupCacheTest from './groupCacheTest'
import requestCapture from './requestCapture'
import overview from './overview'
import channels from './channels'
import accounts from './accounts'
import accountLifecycle from './accountLifecycle'
import accountMonitor from './accountMonitor'
import userSessions from './userSessions'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import safetyPromptAudit from './safetyPromptAudit'
import plugins from './plugins'

const messages = {
  ...moderationUsers,
  ...groupCacheTest,
  ...requestCapture,
  ...overview,
  ...channels,
  ...accounts,
  ...accountLifecycle,
  ...accountMonitor,
  ...userSessions,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...safetyPromptAudit,
  ...plugins,
}

import siteTheme from '@/components/admin/theme/siteTheme.zh'
export default {...messages,settings:{...messages.settings,siteTheme}}
