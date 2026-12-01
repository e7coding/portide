// 发给朋友 / 收朋友的：和不在设备圈里、但装了 Portide 的人传一次东西。
// 发送：选文件、文件夹或写一段文字 → 显示配对码和二维码（10 分钟内有效）→ 对方输入后开始发，只能收一次。
// 接收：输入对方显示的配对码。两边要连着同一个局域网；双方的设备圈都不变。
import { useEffect, useState } from 'react';
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, LinearProgress, Tab, Tabs,
  TextField, Typography,
} from '@mui/material';
import { FilePlus, FolderPlus } from 'lucide-react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Platform, Service, type DropInfo } from '../api/portide';
import { errorText } from '../api/errors';
import { formatBytes } from '../format';
import { useToast } from '../store/toast';
import { fontMono } from '../theme';
import { t } from '../i18n';

export type FriendMode = 'send' | 'receive';

const active = (d: DropInfo | null | undefined) => !!d && (d.status === 'waiting' || d.status === 'sending');
const baseName = (p: string) => p.split(/[\\/]/).filter(Boolean).pop() ?? p;

export function FriendDialog({ open, mode, onMode, onClose }: {
  open: boolean;
  mode: FriendMode;
  onMode: (m: FriendMode) => void;
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const { data: drop } = useQuery({ queryKey: ['drop'], queryFn: () => Service.DropStatus(), enabled: open });
  const close = () => {
    // 还在等对方：关掉就作废，免得配对码一直开着。已经在发的接着发完。
    if (drop?.status === 'waiting') void Service.CancelDrop().then(() => qc.invalidateQueries({ queryKey: ['drop'] }));
    onClose();
  };
  return (
    <Dialog open={open} onClose={close} fullWidth maxWidth="xs">
      <DialogTitle sx={{ pb: 0 }}>{t('和朋友互传')}</DialogTitle>
      <Tabs value={mode} onChange={(_, v: FriendMode) => onMode(v)} sx={{ px: 2 }}>
        <Tab value="send" label={t('发给朋友')} />
        <Tab value="receive" label={t('收朋友的')} />
      </Tabs>
      {mode === 'send' ? <SendPane drop={drop ?? null} onClose={close} /> : <ReceivePane onClose={onClose} />}
    </Dialog>
  );
}

function SendPane({ drop, onClose }: { drop: DropInfo | null; onClose: () => void }) {
  const qc = useQueryClient();
  const [paths, setPaths] = useState<string[]>([]);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [fresh, setFresh] = useState(false); // 结束了的显示一次结果，点"再发一次"回到选择

  useEffect(() => {
    if (active(drop)) setFresh(false);
  }, [drop]);

  const add = (more: string[]) => setPaths((p) => [...p, ...more.filter((x) => !p.includes(x))]);
  const start = async () => {
    setBusy(true);
    setError('');
    try {
      const d = await Service.StartDrop(paths, text.trim() ? [text] : []);
      qc.setQueryData(['drop'], d);
      setPaths([]);
      setText('');
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const cancel = async () => {
    await Service.CancelDrop();
    await qc.invalidateQueries({ queryKey: ['drop'] });
  };

  if (drop && (active(drop) || !fresh) && drop.status !== 'cancelled') {
    return <DropProgress drop={drop} onCancel={cancel} onAgain={() => setFresh(true)} onClose={onClose} />;
  }
  return (
    <>
      <DialogContent>
        <Typography variant="body2" sx={{ color: 'portide.muted', mb: 2 }}>
          {t('对方不用加入你的设备圈：装好 Portide，在"设备"里点"收朋友的"，输入这里显示的配对码就能收到。两台设备要连着同一个 Wi-Fi')}
        </Typography>
        <Box sx={{ display: 'flex', gap: 1, mb: 1.5 }}>
          <Button size="small" variant="tonal" startIcon={<FilePlus size={14} />}
            onClick={async () => add(await Platform.PickFiles())}>
            {t('选择文件')}
          </Button>
          <Button size="small" variant="tonal" startIcon={<FolderPlus size={14} />}
            onClick={async () => {
              const dir = await Platform.PickFolder(t('选择要发送的文件夹'));
              if (dir) add([dir]);
            }}>
            {t('选择文件夹')}
          </Button>
        </Box>
        {paths.length > 0 && (
          <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.5, mb: 1.5 }}>
            {paths.map((p) => (
              <Chip key={p} size="small" label={baseName(p)} title={p} onDelete={() => setPaths((ps) => ps.filter((x) => x !== p))} />
            ))}
          </Box>
        )}
        <TextField
          fullWidth multiline minRows={2} maxRows={6} size="small"
          placeholder={t('也可以写一段文字')}
          value={text} onChange={(e) => setText(e.target.value)}
          slotProps={{ htmlInput: { 'aria-label': t('也可以写一段文字') } }}
        />
        {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('取消')}</Button>
        <Button variant="contained" disabled={busy || (paths.length === 0 && !text.trim())} onClick={() => void start()}>
          {t('生成配对码')}
        </Button>
      </DialogActions>
    </>
  );
}

function DropProgress({ drop, onCancel, onAgain, onClose }: {
  drop: DropInfo;
  onCancel: () => void;
  onAgain: () => void;
  onClose: () => void;
}) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (drop.status !== 'waiting') return;
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [drop.status]);
  const left = Math.max(0, Math.round((drop.expiresAt - now) / 1000));
  const pct = drop.bytesTotal > 0 ? (drop.bytesDone / drop.bytesTotal) * 100 : 0;
  return (
    <>
      <DialogContent sx={{ textAlign: 'center' }}>
        <Typography variant="body2" sx={{ color: 'portide.muted', mb: 1 }}>{drop.summary}</Typography>
        {drop.status === 'waiting' && (
          <>
            {drop.qr && (
              <Box component="img" src={drop.qr} alt={t('二维码')}
                sx={{ width: 180, height: 180, imageRendering: 'pixelated', borderRadius: 1, my: 1 }} />
            )}
            <Typography sx={{ fontFamily: fontMono, fontSize: 32, fontWeight: 600, letterSpacing: 2 }} data-testid="drop-code">
              {drop.code}
            </Typography>
            <Typography variant="body2" sx={{ color: 'portide.muted', mt: 1 }}>
              {t('请对方在 Portide 里输入这个配对码，或用手机扫码')}
            </Typography>
            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 1, mt: 2 }}>
              <CircularProgress size={14} />
              <Typography variant="caption" sx={{ color: 'portide.muted' }}>
                {t('等待对方… {m}:{s} 后失效', { m: Math.floor(left / 60), s: String(left % 60).padStart(2, '0') })}
              </Typography>
            </Box>
          </>
        )}
        {drop.status === 'sending' && (
          <Box sx={{ py: 2 }}>
            <Typography sx={{ mb: 1.5 }}>{t('正在发给「{name}」', { name: drop.peer })}</Typography>
            <LinearProgress variant={drop.bytesTotal > 0 ? 'determinate' : 'indeterminate'} value={pct} />
            <Typography variant="caption" sx={{ color: 'portide.muted', display: 'block', mt: 1 }}>
              {formatBytes(drop.bytesDone)} / {formatBytes(drop.bytesTotal)}
            </Typography>
          </Box>
        )}
        {drop.status === 'done' && <Alert severity="success">{t('已发给「{name}」', { name: drop.peer })}</Alert>}
        {drop.status === 'failed' && <Alert severity="error">{drop.error || t('没有发出去')}</Alert>}
        {drop.status === 'expired' && <Alert severity="info">{t('配对码已过期，没有人来收')}</Alert>}
      </DialogContent>
      <DialogActions>
        {active(drop) ? (
          <>
            <Button onClick={onClose}>{drop.status === 'sending' ? t('在后台继续') : t('关闭')}</Button>
            <Button color="error" onClick={onCancel}>{t('取消发送')}</Button>
          </>
        ) : (
          <>
            <Button onClick={onClose}>{t('关闭')}</Button>
            <Button variant="contained" onClick={onAgain}>{t('再发一次')}</Button>
          </>
        )}
      </DialogActions>
    </>
  );
}

function ReceivePane({ onClose }: { onClose: () => void }) {
  const toast = useToast();
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const digits = code.replace(/\D/g, '');
  const receive = async () => {
    setBusy(true);
    setError('');
    try {
      const r = await Service.ReceiveDrop(code);
      toast.success(t('「{name}」开始发来了，在"传输"里看进度', { name: r.peer }));
      setCode('');
      onClose();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <DialogContent>
        <Typography variant="body2" sx={{ color: 'portide.muted', mb: 2 }}>
          {t('输入朋友的 Portide 上显示的 8 位配对码。收到的东西放在保存位置里，也会出现在"全部设备"的时间线里')}
        </Typography>
        <TextField
          autoFocus fullWidth placeholder="1234-5678" value={code}
          onChange={(e) => setCode(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && digits.length === 8 && !busy) void receive();
          }}
          slotProps={{ htmlInput: { 'aria-label': t('配对码'), style: { fontFamily: fontMono, fontSize: 22, letterSpacing: 2, textAlign: 'center' } } }}
        />
        {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('取消')}</Button>
        <Button variant="contained" disabled={busy || digits.length !== 8} onClick={() => void receive()}
          startIcon={busy ? <CircularProgress size={14} color="inherit" /> : undefined}>
          {t('开始接收')}
        </Button>
      </DialogActions>
    </>
  );
}
