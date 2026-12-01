import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { FriendDialog, type FriendMode } from './FriendDialog';
import { renderWithProviders } from '../test/render';
import { Platform, Service, resetPortideMock } from '../test/portideMock';

vi.mock('../api/portide', () => import('../test/portideMock'));

const waiting = {
  id: 1, code: '1234-5678', link: 'portide://drop?code=12345678', qr: 'data:image/png;base64,AA==', expiresAt: Date.now() + 600_000,
  status: 'waiting', peer: '', summary: '合同.pdf（8 B）', bytesDone: 0, bytesTotal: 8, error: '',
};

function Harness({ initial = 'send' as FriendMode, onClose = () => {} }) {
  const [mode, setMode] = useState<FriendMode>(initial);
  return <FriendDialog open mode={mode} onMode={setMode} onClose={onClose} />;
}

beforeEach(() => {
  resetPortideMock();
  Service.DropStatus.mockResolvedValue(null);
});

test('picking a file and getting a code shows the code and QR', async () => {
  const user = userEvent.setup();
  Platform.PickFiles.mockResolvedValue(['/Users/me/合同.pdf']);
  Service.StartDrop.mockResolvedValue(waiting);
  renderWithProviders(<Harness />);
  const go = await screen.findByRole('button', { name: '生成配对码' });
  expect(go).toBeDisabled();
  await user.click(screen.getByRole('button', { name: '选择文件' }));
  expect(await screen.findByText('合同.pdf')).toBeInTheDocument();
  await user.click(go);
  expect(Service.StartDrop).toHaveBeenCalledWith(['/Users/me/合同.pdf'], []);
  expect(await screen.findByTestId('drop-code')).toHaveTextContent('1234-5678');
  expect(screen.getByAltText('二维码')).toHaveAttribute('src', waiting.qr);
});

test('a text alone can be sent', async () => {
  const user = userEvent.setup();
  Service.StartDrop.mockResolvedValue(waiting);
  renderWithProviders(<Harness />);
  await user.type(await screen.findByLabelText('也可以写一段文字'), '你好');
  await user.click(screen.getByRole('button', { name: '生成配对码' }));
  expect(Service.StartDrop).toHaveBeenCalledWith([], ['你好']);
});

test('closing while waiting cancels the code', async () => {
  const user = userEvent.setup();
  const onClose = vi.fn();
  Service.DropStatus.mockResolvedValue(waiting);
  renderWithProviders(<Harness onClose={onClose} />);
  await screen.findByTestId('drop-code');
  await user.click(screen.getByRole('button', { name: '关闭' }));
  expect(Service.CancelDrop).toHaveBeenCalled();
  expect(onClose).toHaveBeenCalled();
});

test('sending shows progress and the friend name', async () => {
  Service.DropStatus.mockResolvedValue({ ...waiting, status: 'sending', peer: '小王的手机', bytesDone: 4 });
  renderWithProviders(<Harness />);
  expect(await screen.findByText('正在发给「小王的手机」')).toBeInTheDocument();
  expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '50');
});

test('receiving with a code', async () => {
  const user = userEvent.setup();
  const onClose = vi.fn();
  Service.ReceiveDrop.mockResolvedValue({ peer: '小王的电脑' });
  renderWithProviders(<Harness initial="receive" onClose={onClose} />);
  const go = screen.getByRole('button', { name: '开始接收' });
  await user.type(screen.getByLabelText('配对码'), '1234');
  expect(go).toBeDisabled();
  await user.type(screen.getByLabelText('配对码'), '-5678');
  await user.click(go);
  expect(Service.ReceiveDrop).toHaveBeenCalledWith('1234-5678');
  await waitFor(() => expect(onClose).toHaveBeenCalled());
});

test('a wrong code shows the error', async () => {
  const user = userEvent.setup();
  Service.ReceiveDrop.mockRejectedValue(new Error('配对码不正确'));
  renderWithProviders(<Harness initial="receive" />);
  await user.type(screen.getByLabelText('配对码'), '12345678');
  await user.click(screen.getByRole('button', { name: '开始接收' }));
  expect(await screen.findByText('配对码不正确')).toBeInTheDocument();
});
