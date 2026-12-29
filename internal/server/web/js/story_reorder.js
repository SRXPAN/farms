'use strict';
// Accessible storyboard scene reordering via pointer/drag AND keyboard buttons (UX8; native vanilla, zero external deps).
(() => {
  const { el, box, btn } = FW;

  FW.sceneReorderControls = (index, total, onMove) => {
    const up = btn('Вгору', () => onMove(index, index - 1), 'up', 'small ghost', { why: index <= 0 && 'Це вже перша сцена', 'aria-label': `Перемістити сцену ${index + 1} вище` });
    const down = btn('Вниз', () => onMove(index, index + 1), 'down', 'small ghost', { why: index >= total - 1 && 'Це вже остання сцена', 'aria-label': `Перемістити сцену ${index + 1} нижче` });
    return box('row story-reorder-btns', up, down);
  };

  FW.moveSceneItem = (list, from, to) => {
    if (!Array.isArray(list) || from < 0 || to < 0 || from >= list.length || to >= list.length || from === to) return false;
    const [item] = list.splice(from, 1);
    list.splice(to, 0, item);
    return true;
  };
})();
