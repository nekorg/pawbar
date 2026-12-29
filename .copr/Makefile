# copr runs this to make the source rpm
srpm:
	rpmbuild -bs --define "_disable_source_fetch 0" --define "_sourcedir /tmp" --define "_srcrpmdir $(outdir)" $(spec)
