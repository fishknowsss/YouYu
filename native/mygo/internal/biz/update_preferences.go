package biz

import "errors"

func (s *Service) UpdateProxyOnly() (bool, error) {
	if s == nil || s.settings == nil {
		return true, errors.New("无法读取更新设置")
	}
	settings, err := s.CurrentSettings()
	if err != nil {
		return true, err
	}
	return settings.UpdateProxyOnly, nil
}

// Use the same invalidation as connection tests on node, network and session changes.
func (s *Service) UpdateNetworkGeneration() uint64 {
	_, generation, _ := s.tests.snapshot()
	return generation
}
