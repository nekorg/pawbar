PORTNAME=	pawbar
DISTVERSIONPREFIX=	v
DISTVERSION=	0.3.1
CATEGORIES=	x11 wayland

MAINTAINER=	harsh@codelif.in
COMMENT=	Status bar made of kitty windows
WWW=		https://github.com/nekorg/pawbar

LICENSE=	BSD3CLAUSE
LICENSE_FILE=	${WRKSRC}/LICENSE

ONLY_FOR_ARCHS=	aarch64 amd64

# the libraries are dlopened
RUN_DEPENDS=	${LOCALBASE}/lib/libfontconfig.so:x11-fonts/fontconfig \
		${LOCALBASE}/lib/libfreetype.so:print/freetype2 \
		${LOCALBASE}/lib/libharfbuzz.so:print/harfbuzz \
		kitty>=0.42.2:x11/kitty

USES=		cargo gmake go:modules,no_targets tar
USE_GITHUB=	yes
GH_ACCOUNT=	nekorg

GO_MODULE=	github.com/nekorg/pawbar
GO_MOD_DIST=	github

CARGO_SRC_SUBDIR=	native/resvg
# where the project's makefile looks for the library
CARGO_TARGET_DIR=	${CARGO_WRKSRC}/target

MAKE_ENV=	${GO_ENV} ${CARGO_ENV} GOFLAGS="-mod=vendor -trimpath"
MAKE_ARGS=	VERSION=${DISTVERSIONFULL} GOLDFLAGS="-s -w"
ALL_TARGET=	pawbar

PLIST_FILES=	bin/pawbar \
		share/man/man1/pawbar.1.gz
PORTEXAMPLES=	*

OPTIONS_DEFINE=	EXAMPLES

post-install-EXAMPLES-on:
	@${MKDIR} ${STAGEDIR}${EXAMPLESDIR}
	cd ${WRKSRC}/docs/examples && ${COPYTREE_SHARE} . ${STAGEDIR}${EXAMPLESDIR}

.include <bsd.port.mk>
