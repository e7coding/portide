// 浏览另一台电脑的共享文件夹（只读）：面包屑导航、文件夹点进去、勾选文件或文件夹后"下载"。
// 下载就是请对方把它们发过来：对方排进自己的发送队列，送达后和平常收到的一样出现在时间线里。
import { useCallback, useEffect, useState } from 'react';
import {
  Alert, Box, Breadcrumbs, Button, Checkbox, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Link, List,
  ListItemButton, Typography,
} from '@mui/material';
import { ChevronRight, Download } from 'lucide-react';
import { Service, type Device, type ShareListing } from '../../api/portide';
import { errorText } from '../../api/errors';
import { FileTypeIcon } from '../../components/FileTypeIcon';
import { formatBytes, formatTime } from '../../format';
import { fileKind } from '../../icons';
import { useToast } from '../../store/toast';
import { t } from '../../i18n';

const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);

export function ShareBrowser({ device, open, onClose }: { device: Device; open: boolean; onClose: () => void }) {
  const toast = useToast();
  const [path, setPath] = useState('');
  const [listing, setListing] = useState<ShareListing | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [fetching, setFetching] = useState(false);

  const load = useCallback(
    async (p: string) => {
      setLoading(true);
      setError('');
      try {
        const l = await Service.BrowseShare(device.keyId, p);
        setListing(l);
        setPath(p);
        setSelected(new Set());
      } catch (err) {
        setError(errorText(err));
      } finally {
        setLoading(false);
      }
    },
    [device.keyId],
  );

  useEffect(() => {
    if (open) void load('');
    else {
      setListing(null);
      setPath('');
      setError('');
    }
  }, [open, load]);

  const toggle = (name: string) =>
    setSelected((s) => {
      const next = new Set(s);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });

  const fetch = async () => {
    const paths = [...selected].sort().map((n) => join(path, n));
    if (paths.length === 0) return;
    setFetching(true);
    try {
      const r = await Service.FetchShare(device.keyId, paths);
      toast.success(t('「{name}」正在发过来（{size}），收到后在时间线里', { name: device.name, size: formatBytes(r.total) }));
      setSelected(new Set());
    } catch (err) {
      toast.error(errorText(err));
    } finally {
      setFetching(false);
    }
  };

  const crumbs = path ? path.split('/') : [];
  const entries = listing?.entries ?? [];
  const bytes = entries.filter((e) => selected.has(e.name)).reduce((n, e) => n + e.size, 0);
  const hasDir = entries.some((e) => e.dir && selected.has(e.name));

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>{t('「{name}」的共享文件夹', { name: device.name })}</DialogTitle>
      <DialogContent dividers sx={{ minHeight: 360, p: 0 }}>
        {listing && (
          <Breadcrumbs separator={<ChevronRight size={14} />} sx={{ px: 2.5, py: 1.25 }} aria-label={t('位置')}>
            {[listing.name, ...crumbs].map((c, i, all) =>
              i === all.length - 1 ? (
                <Typography key={i} color="text.primary" sx={{ fontWeight: 600 }}>
                  {c}
                </Typography>
              ) : (
                <Link key={i} component="button" underline="hover" color="inherit" onClick={() => void load(crumbs.slice(0, i).join('/'))}>
                  {c}
                </Link>
              ),
            )}
          </Breadcrumbs>
        )}
        {error && (
          <Alert severity="warning" sx={{ m: 2 }}>
            {error}
          </Alert>
        )}
        {loading && !listing && (
          <Box sx={{ display: 'grid', placeItems: 'center', py: 8 }}>
            <CircularProgress size={28} />
          </Box>
        )}
        {listing && entries.length === 0 && (
          <Typography sx={{ px: 2.5, py: 4, color: 'portide.muted' }}>{t('这个文件夹是空的')}</Typography>
        )}
        <List dense disablePadding sx={{ opacity: loading ? 0.6 : 1 }}>
          {entries.map((e) => (
            <ListItemButton key={e.name} onClick={() => (e.dir ? void load(join(path, e.name)) : toggle(e.name))} sx={{ gap: 1.5, px: 2 }}>
              <Checkbox
                size="small"
                checked={selected.has(e.name)}
                onClick={(ev) => {
                  ev.stopPropagation();
                  toggle(e.name);
                }}
                slotProps={{ input: { 'aria-label': t('选择「{name}」', { name: e.name }) } }}
              />
              <FileTypeIcon kind={e.dir ? 'folder' : fileKind(e.name)} size={30} />
              <Box sx={{ flex: 1, minWidth: 0 }}>
                <Typography noWrap>{e.name}</Typography>
                <Typography variant="caption" sx={{ color: 'portide.muted' }}>
                  {e.dir ? formatTime(e.mtime) : `${formatBytes(e.size)} · ${formatTime(e.mtime)}`}
                </Typography>
              </Box>
              {e.dir && <ChevronRight size={16} />}
            </ListItemButton>
          ))}
        </List>
        {listing?.truncated && (
          <Typography variant="caption" sx={{ display: 'block', px: 2.5, py: 1, color: 'portide.muted' }}>
            {t('文件太多，只列出了前一部分')}
          </Typography>
        )}
      </DialogContent>
      <DialogActions>
        <Typography variant="body2" sx={{ flex: 1, pl: 1.5, color: 'portide.muted' }}>
          {selected.size > 0 && (hasDir ? t('已选 {n} 项', { n: selected.size }) : t('已选 {n} 项 · {size}', { n: selected.size, size: formatBytes(bytes) }))}
        </Typography>
        <Button onClick={onClose}>{t('关闭')}</Button>
        <Button variant="contained" startIcon={<Download size={16} />} disabled={selected.size === 0 || fetching} onClick={() => void fetch()}>
          {t('下载')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
