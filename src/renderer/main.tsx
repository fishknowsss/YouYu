import { StrictMode } from 'react';
import { RendererErrorBoundary } from './components/RendererErrorBoundary';
import { mountDesktopRenderer } from './desktop/bootstrap';
import './styles.css';

mountDesktopRenderer((RendererRoot) => (
  <StrictMode>
    <RendererErrorBoundary>
      <RendererRoot />
    </RendererErrorBoundary>
  </StrictMode>
));
