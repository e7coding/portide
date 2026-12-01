// 设置 › 共享：把一个文件夹共享给设备圈里的其他设备（只读，默认不共享）。手机和别的电脑在设备详情里
// "浏览共享文件夹"，挑文件下载；它们不能改动、删除或上传任何东西。
import { Box, Button, Switch, Typography } from '@mui/material';
import { FolderOpen } from 'lucide-react';
import { Platform, Service } from '../../api/portide';
import { useSettings } from '../../api/queries';
import { useRun } from '../../api/useRun';
import { fontMono } from '../../theme';
import { friendlyPath, SettingRow, SettingsCard, useSave } from './parts';
import { t } from '../../i18n';

export function Share() {
  const save = useSave();
  const run = useRun();
  const { data: s } = useSettings();
  if (!s) return null;
  const pick = async () => {
    const dir = await run(() => Platform.PickFolder(t('选择要共享的文件夹')));
    if (dir) await save(() => Service.SetShareDir(dir));
  };
  const shared = s.shareDir !== '';
  return (
    <SettingsCard title={t('共享')} showTitle={false}>
      <SettingRow
        title={t('共享一个文件夹')}
        hint={t('设备圈里的手机和电脑可以浏览这个文件夹、挑文件下载到它们那里；只能读，不能改动、删除或上传。隐藏文件不显示')}
        control={
          <Switch
            checked={shared}
            disabled={!s.canShare}
            onChange={(e) => (e.target.checked ? void pick() : void save(() => Service.SetShareDir('')))}
            slotProps={{ input: { 'aria-label': t('共享一个文件夹') } }}
          />
        }
      />
      {shared && (
        <SettingRow
          title={t('共享的文件夹')}
          hint={
            <>
              <Box component="span" sx={{ color: 'portide.fg2', fontWeight: 500 }}>
                {friendlyPath(s.shareDir)}
              </Box>
              <Box component="span" sx={{ display: 'block', fontFamily: fontMono, fontSize: 12, wordBreak: 'break-all' }} title={s.shareDir}>
                {s.shareDir}
              </Box>
            </>
          }
          control={
            <Button size="small" variant="tonal" startIcon={<FolderOpen size={14} />} onClick={() => void pick()}>
              {t('更改')}
            </Button>
          }
        />
      )}
      <SettingRow
        title={t('谁能看到')}
        hint={
          <Typography variant="body2" component="span" sx={{ color: 'portide.muted' }}>
            {t('只有设备圈里的设备，经过和发送文件一样的端到端加密连接。这台电脑要开着 Portide，对方才能浏览')}
          </Typography>
        }
      />
    </SettingsCard>
  );
}
