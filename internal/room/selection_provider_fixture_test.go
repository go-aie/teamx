package room

func selectionProvider(in platformSelectionInput) string {
	return defaultPlatformCatalog().SelectionProvider(in)
}
