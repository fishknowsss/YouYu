/* global expected */
const ensure = (ok, message) => {
  if (!ok) throw new Error(message);
};
const call = (op, input = {}) => window.mygo.call('Desktop.Invoke', op, input);
const denied = async (op, input = {}) => {
  try {
    await call(op, input);
  } catch (error) {
    ensure(String(error).includes('permission denied'), `Unexpected rejection: ${error}`);
    return;
  }
  throw new Error(`Unauthorized operation accepted: ${op}`);
};
if (expected.role === 'unknown') {
  await denied('role');
  return { page: 'desktop-unknown-caller', rejected: true };
}
const reply = await call('role');
ensure(reply.role === expected.role, `Wrong native role: ${reply.role}`);
const wanted = {
  pet: ['onPetStateUpdated', 'wavePet', 'startPetDrag', 'stopPetDrag', 'setPetMousePassthrough', 'showMainWindow'],
  notice: ['getSnapshot', 'onSnapshotUpdated', 'acknowledgeUserNotice']
};
if (wanted[expected.role]) {
  ensure(
    JSON.stringify(Object.keys(window.youyu).sort()) === JSON.stringify(wanted[expected.role].sort()),
    'Auxiliary API has excessive capabilities'
  );
}
if (expected.role === 'pet') {
  await denied('publishNotice', { snapshot: {} });
  await denied('notice');
  await denied('acknowledge', { revision: 1 });
  ensure(!reply.snapshot.userNotice, 'Pet received notice content');
  window.__petEvents = [];
  window.mygo.on('youyu:pet', (state) => window.__petEvents.push(state));
} else if (expected.role === 'notice') {
  await denied('wave');
  await denied('startDrag');
  await denied('showMain');
  const snapshot = await window.youyu.getSnapshot();
  ensure(
    Object.keys(snapshot).every((key) => key === 'userNotice'),
    'Notice received a full business snapshot'
  );
  ensure(snapshot.userNotice?.revision === 1, 'Initial main notice did not reach the notice window');
} else {
  await denied('hitRegion', { region: { x: 0, y: 0, width: 190, height: 212 } });
  ensure(
    typeof window.youyu.start === 'function' && typeof window.youyu.saveSettings === 'function',
    'Main mock API missing'
  );
}
await denied('installUpdate');
const originalUrl = location.href;
history.replaceState(null, '', '/?native=1&view=main&role=main');
ensure((await call('role')).role === expected.role, 'URL spoof changed the native role');
if (expected.role !== 'main') await denied('publishNotice', { snapshot: {} });
history.replaceState(null, '', originalUrl);
ensure(!window.__youyuSmokeErrors?.length, `Native bridge page errors: ${window.__youyuSmokeErrors}`);
return { page: `desktop-${expected.role}-permissions`, role: reply.role, rejected: true };
