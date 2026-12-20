<?php
/**
 * Plugin Name: SEO Desk Connector
 * Description: Lets your own copy of SEO Desk apply the fixes you approve: titles, descriptions, alt text, links, redirects and article edits.
 * Version: 1.0.0
 * Requires at least: 6.2
 * Requires PHP: 7.4
 * Author: MetaTag Studio
 * License: GPL-2.0-or-later
 */

if ( ! defined( 'ABSPATH' ) ) {
	exit;
}

final class SEO_Desk_Connector {
	const VERSION   = '1.0.0';
	const REDIRECTS = 'seo_desk_redirects';

	public static function start() {
		add_action( 'rest_api_init', array( __CLASS__, 'routes' ) );
		add_action( 'template_redirect', array( __CLASS__, 'redirect' ), 1 );
		add_filter( 'pre_get_document_title', array( __CLASS__, 'own_title' ), 20 );
		add_action( 'wp_head', array( __CLASS__, 'own_desc' ), 1 );
	}

	public static function routes() {
		$can = function () {
			return current_user_can( 'edit_others_posts' ) && current_user_can( 'edit_published_posts' );
		};
		foreach ( array( 'status' => 'GET', 'pages' => 'POST', 'links' => 'POST', 'apply' => 'POST' ) as $name => $method ) {
			register_rest_route( 'seo-desk/v1', '/' . $name, array(
				'methods'             => $method,
				'callback'            => array( __CLASS__, $name ),
				'permission_callback' => $can,
			) );
		}
	}

	private static function seo() {
		if ( defined( 'RANK_MATH_VERSION' ) ) {
			return 'rankmath';
		}
		if ( defined( 'WPSEO_VERSION' ) ) {
			return 'yoast';
		}
		if ( defined( 'AIOSEO_VERSION' ) || defined( 'SEOPRESS_VERSION' ) || defined( 'THE_SEO_FRAMEWORK_VERSION' ) ) {
			return 'other';
		}
		return 'none';
	}

	private static function keys() {
		$k = array(
			'rankmath' => array( 'rank_math_title', 'rank_math_description' ),
			'yoast'    => array( '_yoast_wpseo_title', '_yoast_wpseo_metadesc' ),
			'none'     => array( '_seo_desk_title', '_seo_desk_desc' ),
		);
		$s = self::seo();
		return isset( $k[ $s ] ) ? $k[ $s ] : null;
	}

	public static function status() {
		return array(
			'version'   => self::VERSION,
			'seo'       => self::seo(),
			'name'      => get_bloginfo( 'name' ),
			'user'      => wp_get_current_user()->display_name,
			'redirects' => current_user_can( 'manage_options' ),
			'content'   => current_user_can( 'unfiltered_html' ),
		);
	}

	private static function find( $url ) {
		$id = url_to_postid( $url );
		if ( ! $id && untrailingslashit( $url ) === untrailingslashit( home_url() ) ) {
			$id = (int) get_option( 'page_on_front' );
		}
		return $id ? get_post( $id ) : null;
	}

	private static function page( $p ) {
		$k = self::keys();
		return array(
			'id'      => $p->ID,
			'title'   => $p->post_title,
			'status'  => $p->post_status,
			'edit'    => admin_url( 'post.php?post=' . $p->ID . '&action=edit' ),
			'seo'     => $k ? (string) get_post_meta( $p->ID, $k[0], true ) : '',
			'desc'    => $k ? (string) get_post_meta( $p->ID, $k[1], true ) : '',
			'content' => $p->post_content,
			'hash'    => sha1( $p->post_content ),
			'builder' => self::builder( $p->ID ),
			'can'     => current_user_can( 'edit_post', $p->ID ),
		);
	}

	// Page builders keep the real layout elsewhere, so editing the text here would do nothing or break it.
	private static function builder( $id ) {
		return 'builder' === get_post_meta( $id, '_elementor_edit_mode', true )
			|| 'on' === get_post_meta( $id, '_et_pb_use_builder', true )
			|| (bool) get_post_meta( $id, '_fl_builder_enabled', true )
			|| (bool) get_post_meta( $id, '_bricks_page_content_2', true );
	}

	public static function pages( WP_REST_Request $r ) {
		$out = array();
		foreach ( array_slice( (array) $r['urls'], 0, 50 ) as $u ) {
			$p = is_string( $u ) ? self::find( $u ) : null;
			if ( $p ) {
				$out[ $u ] = self::page( $p );
			}
		}
		return (object) $out;
	}

	// Two spellings of one address count as the same: relative or full, with or without the last slash.
	private static function norm( $u ) {
		$u = html_entity_decode( trim( $u ), ENT_QUOTES );
		if ( 0 === strpos( $u, '//' ) ) {
			$u = 'https:' . $u;
		} elseif ( 0 === strpos( $u, '/' ) ) {
			$u = home_url( $u );
		}
		$p = wp_parse_url( $u );
		if ( empty( $p['host'] ) ) {
			return '';
		}
		$scheme = isset( $p['scheme'] ) ? $p['scheme'] : 'https';
		$host   = strtolower( $p['host'] ) . ( isset( $p['port'] ) ? ':' . $p['port'] : '' );
		return $scheme . '://' . $host . untrailingslashit( rawurldecode( isset( $p['path'] ) ? $p['path'] : '/' ) ) . ( isset( $p['query'] ) ? '?' . $p['query'] : '' );
	}

	private static function swap_links( $html, $from, $to, &$n, &$text ) {
		$n    = 0;
		$want = self::norm( $from );
		$done = preg_replace_callback(
			'~<a\b([^>]*?\bhref\s*=\s*)(["\'])(.*?)\2([^>]*)>(.*?)</a>~is',
			function ( $m ) use ( $want, $to, &$n, &$text ) {
				if ( '' === $want || SEO_Desk_Connector::norm_public( $m[3] ) !== $want ) {
					return $m[0];
				}
				$n++;
				$text = wp_strip_all_tags( $m[5] );
				if ( '' === $to ) {
					return $m[5];
				}
				return '<a' . $m[1] . $m[2] . esc_url( $to ) . $m[2] . $m[4] . '>' . $m[5] . '</a>';
			},
			$html
		);
		return null === $done ? $html : $done;
	}

	public static function norm_public( $u ) {
		return self::norm( $u );
	}

	public static function links( WP_REST_Request $r ) {
		$out = array();
		foreach ( array_slice( (array) $r['pairs'], 0, 300 ) as $i => $x ) {
			$p    = self::find( (string) $x['url'] );
			$n    = 0;
			$text = '';
			if ( $p && ! self::builder( $p->ID ) ) {
				self::swap_links( $p->post_content, (string) $x['from'], '#', $n, $text );
			}
			$out[ $i ] = array( 'id' => $p ? $p->ID : 0, 'count' => $n, 'text' => $text, 'title' => $p ? $p->post_title : '' );
		}
		return $out;
	}

	private static function bad( $text ) {
		return new WP_Error( 'seo_desk', $text, array( 'status' => 409 ) );
	}

	private static function save_content( $p, $new ) {
		if ( ! current_user_can( 'unfiltered_html' ) ) {
			return self::bad( 'This WordPress user may not edit page code. Connect with an administrator.' );
		}
		if ( self::builder( $p->ID ) ) {
			return self::bad( 'This page is made with a page builder. Edit it there.' );
		}
		$old = $p->post_content;
		$ok  = wp_update_post( wp_slash( array( 'ID' => $p->ID, 'post_content' => $new ) ), true );
		if ( is_wp_error( $ok ) ) {
			return $ok;
		}
		return array( 'before' => $old, 'hash' => sha1( get_post( $p->ID )->post_content ) );
	}

	private static function purge( $id ) {
		clean_post_cache( $id );
		do_action( 'litespeed_purge_post', $id );
		if ( function_exists( 'rocket_clean_post' ) ) {
			rocket_clean_post( $id );
		}
		if ( function_exists( 'w3tc_flush_post' ) ) {
			w3tc_flush_post( $id );
		}
		if ( function_exists( 'wp_cache_post_change' ) ) {
			wp_cache_post_change( $id );
		}
		if ( 'yoast' === self::seo() && function_exists( 'YoastSEO' ) ) {
			try {
				YoastSEO()->classes->get( 'Yoast\WP\SEO\Integrations\Watchers\Indexable_Post_Watcher' )->build_indexable( $id );
			} catch ( \Throwable $e ) {
				unset( $e );
			}
		}
	}

	/** Every change names the value it expects to find, so nothing newer is ever overwritten. */
	public static function apply( WP_REST_Request $r ) {
		$kind = (string) $r['kind'];
		$new  = (string) $r['value'];
		$old  = (string) $r['old'];

		if ( 'redirect' === $kind ) {
			if ( ! current_user_can( 'manage_options' ) ) {
				return self::bad( 'Redirects need an administrator.' );
			}
			$all  = (array) get_option( self::REDIRECTS, array() );
			$from = self::path( (string) $r['from'] );
			if ( '' === $from || '/' === $from ) {
				return self::bad( 'The home page cannot be redirected.' );
			}
			$was = isset( $all[ $from ] ) ? $all[ $from ] : '';
			if ( $was !== $old ) {
				return self::bad( 'This redirect was changed since.' );
			}
			if ( '' === $new ) {
				unset( $all[ $from ] );
			} else {
				if ( wp_validate_redirect( $new, '' ) === '' ) {
					return self::bad( 'Redirects may only go to a page on this site.' );
				}
				$to = self::path( $new );
				if ( $to === $from || isset( $all[ $to ] ) ) {
					return self::bad( 'That would send visitors round in a circle.' );
				}
				$all[ $from ] = esc_url_raw( $new );
			}
			update_option( self::REDIRECTS, $all, true );
			return array( 'before' => $was );
		}

		$p = get_post( (int) $r['id'] );
		if ( ! $p || ! current_user_can( 'edit_post', $p->ID ) ) {
			return self::bad( 'This page is gone, or this user may not edit it.' );
		}
		$out = null;
		switch ( $kind ) {
			case 'title':
			case 'desc':
				$k = self::keys();
				if ( ! $k ) {
					return self::bad( 'This SEO plugin is not supported yet. Rank Math, Yoast or no SEO plugin works.' );
				}
				$k   = $k[ 'title' === $kind ? 0 : 1 ];
				$was = (string) get_post_meta( $p->ID, $k, true );
				if ( $was !== $old ) {
					return self::bad( 'This text was changed in WordPress since. Ask for a new suggestion.' );
				}
				if ( '' === $new ) {
					delete_post_meta( $p->ID, $k );
				} else {
					update_post_meta( $p->ID, $k, wp_slash( sanitize_text_field( $new ) ) );
				}
				$out = array( 'before' => $was, 'after' => (string) get_post_meta( $p->ID, $k, true ) );
				break;
			case 'content':
				if ( sha1( $p->post_content ) !== $old ) {
					return self::bad( 'This page was edited since. Ask for a new suggestion.' );
				}
				$out = self::save_content( $p, $new );
				break;
			case 'link':
				$n    = 0;
				$text = '';
				$html = self::swap_links( $p->post_content, (string) $r['from'], $new, $n, $text );
				if ( ! $n ) {
					return self::bad( 'This link is no longer in the page text. It may be in the menu or theme.' );
				}
				$out = self::save_content( $p, $html );
				break;
			case 'media':
				$was = (string) get_post_meta( $p->ID, '_wp_attachment_image_alt', true );
				if ( $was !== $old ) {
					return self::bad( 'This alt text was changed since.' );
				}
				update_post_meta( $p->ID, '_wp_attachment_image_alt', wp_slash( sanitize_text_field( $new ) ) );
				$out = array( 'before' => $was );
				break;
			case 'alt':
				$out = self::set_alt( $p, (string) $r['from'], sanitize_text_field( $new ) );
				break;
			default:
				return self::bad( 'Unknown change.' );
		}
		if ( ! is_wp_error( $out ) ) {
			self::purge( $p->ID );
		}
		return $out;
	}

	private static function set_alt( $p, $src, $alt ) {
		$base = function ( $u ) {
			$path = (string) wp_parse_url( html_entity_decode( $u ), PHP_URL_PATH );
			return preg_replace( '~(-\d+x\d+|-scaled)(?=\.\w+$)~', '', rawurldecode( $path ) );
		};
		$want = $base( $src );
		$n    = 0;
		$html = '' === $want ? $p->post_content : preg_replace_callback(
			'~<img\b[^>]*>~i',
			function ( $m ) use ( $want, $base, $alt, &$n ) {
				if ( ! preg_match( '~\ssrc\s*=\s*(["\'])(.*?)\1~i', $m[0], $s ) || $base( $s[2] ) !== $want ) {
					return $m[0];
				}
				if ( preg_match( '~\salt\s*=\s*(["\'])(.*?)\1~i', $m[0], $a ) ) {
					if ( '' !== trim( $a[2] ) ) {
						return $m[0];
					}
					$m[0] = str_replace( $a[0], '', $m[0] );
				}
				$n++;
				return preg_replace( '~^<img\b~i', '<img alt="' . strtr( esc_attr( $alt ), array( '\\' => '\\\\', '$' => '\\$' ) ) . '"', $m[0] );
			},
			$p->post_content
		);
		$out = array( 'before' => '', 'hash' => '' );
		if ( $n && null !== $html ) {
			$out = self::save_content( $p, $html );
			if ( is_wp_error( $out ) ) {
				return $out;
			}
		}
		$id = attachment_url_to_postid( $src );
		if ( ! $id ) {
			$id = attachment_url_to_postid( preg_replace( '~-\d+x\d+(?=\.\w+$)~', '', strtok( $src, '?' ) ) );
		}
		$out['media'] = 0;
		if ( $id && current_user_can( 'edit_post', $id ) && '' === trim( (string) get_post_meta( $id, '_wp_attachment_image_alt', true ) ) ) {
			update_post_meta( $id, '_wp_attachment_image_alt', wp_slash( $alt ) );
			$out['media'] = $id;
		}
		if ( ! $n && ! $out['media'] ) {
			return self::bad( 'The image is not in the page text or media library, or it already has alt text.' );
		}
		return $out;
	}

	private static function path( $u ) {
		$p = (string) wp_parse_url( $u, PHP_URL_PATH );
		$h = (string) wp_parse_url( home_url(), PHP_URL_PATH );
		if ( '' !== $h && '/' !== $h && 0 === strpos( $p, $h ) ) {
			$p = substr( $p, strlen( $h ) );
		}
		return '/' . trim( rawurldecode( $p ), '/' );
	}

	// Only addresses that would show "not found" are redirected, so a live page is never hidden.
	public static function redirect() {
		if ( ! is_404() || empty( $_SERVER['REQUEST_URI'] ) ) {
			return;
		}
		$all  = (array) get_option( self::REDIRECTS, array() );
		$from = self::path( esc_url_raw( wp_unslash( $_SERVER['REQUEST_URI'] ) ) );
		if ( isset( $all[ $from ] ) && wp_safe_redirect( $all[ $from ], 301, 'SEO Desk' ) ) {
			exit;
		}
	}

	public static function own_title( $t ) {
		if ( 'none' === self::seo() && is_singular() ) {
			$v = get_post_meta( get_queried_object_id(), '_seo_desk_title', true );
			if ( $v ) {
				return esc_html( $v );
			}
		}
		return $t;
	}

	public static function own_desc() {
		if ( 'none' === self::seo() && is_singular() ) {
			$v = get_post_meta( get_queried_object_id(), '_seo_desk_desc', true );
			if ( $v ) {
				echo '<meta name="description" content="' . esc_attr( $v ) . '">' . "\n";
			}
		}
	}
}

SEO_Desk_Connector::start();
